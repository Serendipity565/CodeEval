package store

import (
	"context"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"codeeval/server/internal/domain"
	"golang.org/x/crypto/bcrypt"
)

func TestSeedMockDataReplaysActualResultsAndPreservesExistingData(t *testing.T) {
	snapshot, err := loadRecordedSeed()
	if err != nil {
		t.Fatal(err)
	}
	for _, existing := range []bool{false, true} {
		name := "first import"
		if existing {
			name = "repeated import"
		}
		t.Run(name, func(t *testing.T) {
			rename := assessmentStep{kind: "query", contains: []string{"FROM `users`", "username IN", "FOR UPDATE"}, columns: []string{"id", "username", "role"}}
			if existing {
				rename.rows = [][]driver.Value{{int64(100), "teacher01", "teacher"}}
			}
			steps := []assessmentStep{{kind: "begin"}, rename, {kind: "commit"}, {kind: "begin"}}
			for i, user := range snapshot.Users {
				user := user
				query := assessmentStep{kind: "query", contains: []string{"FROM `users`", "username = ?"}, columns: []string{"id", "role"}}
				if existing {
					query.rows = [][]driver.Value{{int64(100 + i), user.Role}}
				}
				steps = append(steps, query)
				if !existing {
					steps = append(steps, assessmentStep{kind: "exec", contains: []string{"INSERT INTO `users`"}, insertID: int64(100 + i), check: func(args []driver.NamedValue) {
						password, username := false, false
						for _, arg := range args {
							if value, ok := arg.Value.(string); ok {
								if value == user.Username {
									username = true
								}
								if strings.HasPrefix(value, "$2") && bcrypt.CompareHashAndPassword([]byte(value), []byte(mockPassword)) == nil {
									password = true
								}
							}
						}
						if !password || !username {
							t.Fatal("account mapping or password missing")
						}
					}})
				}
			}
			for cIdx, c := range snapshot.Courses {
				courseID := int64(500 + cIdx)
				cQuery := assessmentStep{kind: "query", contains: []string{"FROM `course_records`", "teacher_id = ? AND title = ?"}, columns: []string{"id"}}
				if existing {
					cQuery.rows = [][]driver.Value{{courseID}}
				}
				steps = append(steps, cQuery)
				if !existing {
					steps = append(steps, assessmentStep{kind: "exec", contains: []string{"INSERT INTO `course_records`"}, insertID: courseID})
				}
				for range c.Students {
					steps = append(steps, assessmentStep{kind: "exec", contains: []string{"INSERT INTO `enrollment_records`", "ON DUPLICATE KEY UPDATE"}})
				}
			}
			for bIdx, bundle := range snapshot.Assignments {
				baseAssignID := int64(200 + bIdx)
				assignmentQuery := assessmentStep{kind: "query", contains: []string{"FROM `assignment_records`", "language = ?"}, columns: []string{"id", "course_id"}}
				if existing {
					assignmentQuery.rows = [][]driver.Value{{baseAssignID, int64(500)}}
				}
				steps = append(steps, assignmentQuery)
				if !existing {
					steps = append(steps, assessmentStep{kind: "exec", contains: []string{"INSERT INTO `assignment_records`"}, insertID: baseAssignID})
				}
				for i := range bundle.Assignment.Tests {
					query := assessmentStep{kind: "query", contains: []string{"FROM `test_case_records`"}, columns: []string{"id"}}
					if existing {
						query.rows = [][]driver.Value{{int64(300 + bIdx*100 + i)}}
					}
					steps = append(steps, query)
					if !existing {
						steps = append(steps, assessmentStep{kind: "exec", contains: []string{"INSERT INTO `test_case_records`"}, insertID: int64(300 + bIdx*100 + i)})
					}
				}
				for i, source := range bundle.Submissions {
					source := source
					subID := int64(400 + bIdx*100 + i)
					query := assessmentStep{kind: "query", contains: []string{"FROM `submission_records`"}, columns: []string{"id", "code", "evaluation_json"}}
					if existing {
						query.rows = [][]driver.Value{{subID, "existing student work", []byte(`{"total":71}`)}}
					}
					steps = append(steps, query)
					if !existing {
						steps = append(steps, assessmentStep{kind: "exec", contains: []string{"INSERT INTO `submission_records`"}, insertID: subID, check: func(args []driver.NamedValue) {
							code, result, status := false, false, false
							for _, arg := range args {
								if text, ok := arg.Value.(string); ok {
									if text == source.Code {
										code = true
									}
									if text == "graded" {
										status = true
									}
								}
								if data, ok := arg.Value.([]byte); ok && string(data) == string(source.Evaluation) {
									result = true
								}
							}
							if !code || !result || !status {
								t.Fatal("recorded code or original assessment changed during import")
							}
						}})
					}
					if len(source.AIDetection) > 0 {
						steps = append(steps, assessmentStep{kind: "exec", contains: []string{"INSERT INTO `ai_detection_records`", "ON DUPLICATE KEY UPDATE"}})
					}
				}
			}
			steps = append(steps, assessmentStep{kind: "commit"})
			if err := SeedMockData(assessmentTestStore(t, steps)); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestRecordedCPPCodeMatchesCapturedExecution(t *testing.T) {
	snapshot, err := loadRecordedSeed()
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Users) < 20 || len(snapshot.Courses) < 6 || len(snapshot.Assignments) < 30 {
		t.Fatalf("incomplete captured snapshot: users=%d courses=%d assignments=%d", len(snapshot.Users), len(snapshot.Courses), len(snapshot.Assignments))
	}
	compiler, err := exec.LookPath("clang++")
	if err != nil {
		compiler, err = exec.LookPath("g++")
	}
	if err != nil {
		t.Skip("C++ compiler unavailable")
	}
	checked := 0
	for _, bundle := range snapshot.Assignments {
		if bundle.Assignment.Language != "C++" {
			continue
		}
		for _, sample := range bundle.Submissions {
			var e domain.Evaluation
			if err := json.Unmarshal(sample.Evaluation, &e); err != nil {
				t.Fatal(err)
			}
			if e.Execution == nil || !e.Execution.CompileOK {
				continue
			}
			checked++
			sample := sample
			bundle := bundle
			t.Run(bundle.Assignment.Title+"/"+sample.Student, func(t *testing.T) {
				dir := t.TempDir()
				source, binary := filepath.Join(dir, "main.cpp"), filepath.Join(dir, "main")
				if err := os.WriteFile(source, []byte(sample.Code), 0600); err != nil {
					t.Fatal(err)
				}
				ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
				defer cancel()
				if output, err := exec.CommandContext(ctx, compiler, "-std=c++17", source, "-o", binary).CombinedOutput(); err != nil {
					t.Fatalf("compile: %v\n%s", err, output)
				}
				for i, c := range bundle.Assignment.Tests {
					run := exec.CommandContext(ctx, binary)
					run.Stdin = strings.NewReader(c.Input)
					output, err := run.Output()
					if err != nil {
						t.Fatal(err)
					}
					passed := strings.Join(strings.Fields(string(output)), " ") == strings.Join(strings.Fields(c.Expected), " ")
					if passed != e.Execution.Results[i].Passed {
						t.Fatalf("%s disagrees with captured sandbox result: %q", c.Name, output)
					}
				}
			})
		}
		if checked >= 3 {
			break
		}
	}
	if checked == 0 {
		t.Fatal("no C++ submissions checked")
	}
}

func TestDemoTeacherUsernameMigrationPreservesIdentityAndRejectsCollisions(t *testing.T) {
	for _, test := range []struct {
		name     string
		users    [][]driver.Value
		rename   bool
		conflict bool
	}{
		{name: "fresh database"},
		{name: "existing demo teacher", users: [][]driver.Value{{int64(7), "teacher", "teacher", "preserved-password-hash"}}, rename: true},
		{name: "already renamed", users: [][]driver.Value{{int64(7), "teacher01", "teacher", "preserved-password-hash"}}},
		{name: "occupied target", users: [][]driver.Value{{int64(7), "teacher", "teacher", "old-hash"}, {int64(8), "teacher01", "teacher", "other-hash"}}, conflict: true},
		{name: "unrelated student account", users: [][]driver.Value{{int64(7), "teacher", "student", "preserved-password-hash"}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			steps := []assessmentStep{{kind: "begin"}, {kind: "query", contains: []string{"FROM `users`", "username IN (?,?)", "ORDER BY id ASC", "FOR UPDATE"}, columns: []string{"id", "username", "role", "password_hash"}, rows: test.users}}
			if test.rename {
				steps = append(steps, assessmentStep{kind: "exec", contains: []string{"UPDATE `users` SET `username`=? WHERE id = ? AND username = ? AND role = ?"}, check: func(args []driver.NamedValue) {
					want := []driver.Value{"teacher01", int64(7), "teacher", "teacher"}
					if len(args) != len(want) {
						t.Fatalf("rename changed more than the username: %+v", args)
					}
					for i, value := range want {
						if args[i].Value != value {
							t.Fatalf("rename must preserve user ID and role: %+v", args)
						}
					}
				}})
			}
			end := "commit"
			if test.conflict {
				end = "rollback"
			}
			steps = append(steps, assessmentStep{kind: end})
			s := assessmentTestStore(t, steps)
			err := s.MigrateDemoTeacherUsername()
			if test.conflict {
				if !errors.Is(err, ErrUsernameTaken) {
					t.Fatalf("target collision accepted: %v", err)
				}
			} else if err != nil {
				t.Fatal(err)
			}
		})
	}
}
