package store

import (
	"database/sql/driver"
	"strings"
	"testing"
)

func TestSeedRecordedDataRejectsConflictingRolesBeforeCreatingCourses(t *testing.T) {
	snapshot, err := loadRecordedSeed()
	if err != nil {
		t.Fatal(err)
	}
	steps := []assessmentStep{{kind: "begin"}}
	for i, user := range snapshot.Users {
		role := user.Role
		if user.Username == "student01" {
			role = "teacher"
		}
		steps = append(steps, assessmentStep{kind: "query", contains: []string{"FROM `users`"}, columns: []string{"id", "role"}, rows: [][]driver.Value{{int64(100 + i), role}}})
		if user.Username == "student01" {
			break
		}
	}
	steps = append(steps, assessmentStep{kind: "rollback"})
	err = SeedRecordedData(assessmentTestStore(t, steps), snapshot)
	if err == nil || !strings.Contains(err.Error(), "student01") {
		t.Fatalf("role collision was not rejected: %v", err)
	}
}

func TestSeedRecordedDataPreservesExistingCourseAndAssignmentBinding(t *testing.T) {
	snapshot := recordedSeedTestFixture()
	steps := []assessmentStep{
		{kind: "begin"},
		{kind: "query", contains: []string{"FROM `users`", "username = ?"}, columns: []string{"id", "role"}, rows: [][]driver.Value{{int64(10), "teacher"}}},
		{kind: "query", contains: []string{"FROM `users`", "username = ?"}, columns: []string{"id", "role"}, rows: [][]driver.Value{{int64(11), "student"}}},
		{kind: "query", contains: []string{"FROM `course_records`", "teacher_id = ? AND title = ?"}, columns: []string{"id"}, rows: [][]driver.Value{{int64(50)}}},
		{kind: "exec", contains: []string{"INSERT INTO `enrollment_records`", "ON DUPLICATE KEY UPDATE"}},
		{kind: "query", contains: []string{"FROM `assignment_records`", "language = ?"}, columns: []string{"id", "course_id"}, rows: [][]driver.Value{{int64(200), int64(99)}}},
		{kind: "query", contains: []string{"FROM `test_case_records`"}, columns: []string{"id"}, rows: [][]driver.Value{{int64(300)}}},
		{kind: "query", contains: []string{"FROM `submission_records`"}, columns: []string{"id"}, rows: [][]driver.Value{{int64(400)}}},
		{kind: "commit"},
	}
	if err := SeedRecordedData(assessmentTestStore(t, steps), snapshot); err != nil {
		t.Fatalf("seed should preserve existing course binding without updating: %v", err)
	}
}
