package store

import (
	"encoding/json"
	"fmt"
	"time"

	"codeeval/server/internal/domain"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// RecordedSeed contains a complete snapshot of actual application results
// (users, courses, enrollments, multi-language assignments, test cases,
// graded submissions, and GPU AI detection records) without credentials or jobs.
// Importing it must never call an evaluator or invent replacement scores.
type RecordedSeed struct {
	Version     int                            `json:"version"`
	CapturedAt  time.Time                      `json:"capturedAt"`
	Source      string                         `json:"source"`
	Users       []RecordedSeedUser             `json:"users"`
	Courses     []RecordedSeedCourse           `json:"courses"`
	Assignments []RecordedSeedAssignmentBundle `json:"assignments"`
}

type RecordedSeedCourse struct {
	SourceID    uint     `json:"sourceId"`
	Teacher     string   `json:"teacher"`
	Title       string   `json:"title"`
	Description string   `json:"description"`
	Students    []string `json:"students"`
}

type RecordedSeedAssignmentBundle struct {
	Assignment  RecordedSeedAssignment   `json:"assignment"`
	Submissions []RecordedSeedSubmission `json:"submissions"`
}

type RecordedSeedUser struct {
	Username    string `json:"username"`
	DisplayName string `json:"displayName"`
	Role        string `json:"role"`
}

type RecordedSeedAssignment struct {
	SourceID             uint              `json:"sourceId"`
	CourseSourceID       uint              `json:"courseSourceId"`
	CourseTitle          string            `json:"courseTitle"`
	Teacher              string            `json:"teacher"`
	Title                string            `json:"title"`
	Language             string            `json:"language"`
	Description          string            `json:"description"`
	ReferenceSolution    string            `json:"referenceSolution"`
	StarterCode          string            `json:"starterCode,omitempty"`
	KnowledgeBase        string            `json:"knowledgeBase"`
	Status               string            `json:"status"`
	MaxSubmissions       int               `json:"maxSubmissions"`
	DueAt                time.Time         `json:"dueAt"`
	CreatedAt            time.Time         `json:"createdAt"`
	Rubric               json.RawMessage   `json:"rubric"`
	Tests                []domain.TestCase `json:"tests"`
	LLMEvaluationEnabled bool              `json:"llmEvaluationEnabled"`
}

type RecordedSeedSubmission struct {
	SourceID               uint            `json:"sourceId"`
	Student                string          `json:"student"`
	Code                   string          `json:"code"`
	SubmittedAt            time.Time       `json:"submittedAt"`
	Evaluation             json.RawMessage `json:"evaluation"`
	AIDetection            json.RawMessage `json:"aiDetection,omitempty"`
	AIDetectionGeneratedAt *time.Time      `json:"aiDetectionGeneratedAt,omitempty"`
}

// ExportRecordedSeed captures the entire database (all users, courses,
// enrollments, assignments, test cases, graded submissions, and AI detection
// records) in one consistent read transaction.
func ExportRecordedSeed(db *gorm.DB, excludeSubmissionIDs map[uint]bool) (RecordedSeed, error) {
	snapshot := RecordedSeed{
		Version:    1,
		CapturedAt: time.Now().UTC(),
		Source:     "CodeEval full dataset snapshot (REST API ingestion + sandbox execution + LLM grading + GPU AI detection)",
	}
	err := db.Transaction(func(tx *gorm.DB) error {
		var dbUsers []User
		if err := tx.Select("id", "username", "display_name", "role").Order("id asc").Find(&dbUsers).Error; err != nil {
			return err
		}
		userByID := make(map[uint]User, len(dbUsers))
		for _, u := range dbUsers {
			userByID[u.ID] = u
			snapshot.Users = append(snapshot.Users, RecordedSeedUser{
				Username:    u.Username,
				DisplayName: u.DisplayName,
				Role:        u.Role,
			})
		}

		var dbCourses []CourseRecord
		if err := tx.Order("id asc").Find(&dbCourses).Error; err != nil {
			return err
		}
		var dbEnrollments []EnrollmentRecord
		if err := tx.Order("course_id asc, student_id asc").Find(&dbEnrollments).Error; err != nil {
			return err
		}
		enrolledByCourse := make(map[uint][]string, len(dbCourses))
		for _, en := range dbEnrollments {
			if stu, ok := userByID[en.StudentID]; ok && stu.Role == "student" {
				enrolledByCourse[en.CourseID] = append(enrolledByCourse[en.CourseID], stu.Username)
			}
		}
		courseByID := make(map[uint]CourseRecord, len(dbCourses))
		for _, c := range dbCourses {
			teacher, ok := userByID[c.TeacherID]
			if !ok {
				return fmt.Errorf("course %d missing teacher %d", c.ID, c.TeacherID)
			}
			courseByID[c.ID] = c
			students := enrolledByCourse[c.ID]
			if students == nil {
				students = []string{}
			}
			snapshot.Courses = append(snapshot.Courses, RecordedSeedCourse{
				SourceID:    c.ID,
				Teacher:     teacher.Username,
				Title:       c.Title,
				Description: c.Description,
				Students:    students,
			})
		}

		var dbAIDetections []AIDetectionRecord
		if err := tx.Order("submission_id asc").Find(&dbAIDetections).Error; err != nil {
			return err
		}
		aiBySubID := make(map[uint]AIDetectionRecord, len(dbAIDetections))
		for _, rec := range dbAIDetections {
			aiBySubID[rec.SubmissionID] = rec
		}

		var dbAssignments []AssignmentRecord
		if err := tx.Order("id asc").Find(&dbAssignments).Error; err != nil {
			return err
		}
		for _, a := range dbAssignments {
			teacher, ok := userByID[a.TeacherID]
			if !ok {
				return fmt.Errorf("assignment %d missing teacher %d", a.ID, a.TeacherID)
			}
			course, ok := courseByID[a.CourseID]
			if !ok {
				return fmt.Errorf("assignment %d missing course %d", a.ID, a.CourseID)
			}
			outAssignment := RecordedSeedAssignment{
				SourceID:             a.ID,
				CourseSourceID:       course.ID,
				CourseTitle:          course.Title,
				Teacher:              teacher.Username,
				Title:                a.Title,
				Language:             a.Language,
				Description:          a.Description,
				StarterCode:          a.StarterCode,
				ReferenceSolution:    a.ReferenceSolution,
				KnowledgeBase:        a.KnowledgeBase,
				Status:               a.Status,
				MaxSubmissions:       a.MaxSubmissions,
				DueAt:                a.DueAt.UTC(),
				CreatedAt:            a.CreatedAt.UTC(),
				Rubric:               json.RawMessage(a.RubricJSON),
				LLMEvaluationEnabled: a.LLMEvaluationEnabled,
			}
			var tests []TestCaseRecord
			if err := tx.Where("assignment_id = ?", a.ID).Order("id asc").Find(&tests).Error; err != nil {
				return err
			}
			for _, test := range tests {
				outAssignment.Tests = append(outAssignment.Tests, domain.TestCase{
					Name:      test.Name,
					Input:     test.Input,
					Expected:  test.Expected,
					Hidden:    test.Hidden,
					Weight:    test.Weight,
					TimeoutMS: test.TimeoutMS,
				})
			}

			var subs []SubmissionRecord
			if err := tx.Where("assignment_id = ? AND status = ?", a.ID, "graded").Order("submitted_at asc, id asc").Find(&subs).Error; err != nil {
				return err
			}
			outSubs := make([]RecordedSeedSubmission, 0, len(subs))
			for _, sub := range subs {
				if excludeSubmissionIDs[sub.ID] {
					continue
				}
				stu, ok := userByID[sub.StudentID]
				if !ok || stu.Role != "student" {
					continue
				}
				item := RecordedSeedSubmission{
					SourceID:    sub.ID,
					Student:     stu.Username,
					Code:        sub.Code,
					SubmittedAt: sub.SubmittedAt.UTC(),
					Evaluation:  json.RawMessage(sub.EvaluationJSON),
				}
				if aiRec, ok := aiBySubID[sub.ID]; ok && len(aiRec.ResultJSON) > 0 {
					item.AIDetection = json.RawMessage(aiRec.ResultJSON)
					genAt := aiRec.GeneratedAt.UTC()
					item.AIDetectionGeneratedAt = &genAt
				}
				outSubs = append(outSubs, item)
			}
			snapshot.Assignments = append(snapshot.Assignments, RecordedSeedAssignmentBundle{
				Assignment:  outAssignment,
				Submissions: outSubs,
			})
		}
		return ValidateRecordedSeed(snapshot)
	})
	return snapshot, err
}

func isValidSeedLanguage(lang string) bool {
	switch lang {
	case "C++", "Python", "Java", "Go", "C":
		return true
	default:
		return false
	}
}

type seedCourseKey struct{ teacher, title string }

func ValidateRecordedSeed(snapshot RecordedSeed) error {
	if snapshot.Version != 1 || snapshot.CapturedAt.IsZero() || len(snapshot.Users) == 0 || len(snapshot.Courses) == 0 || len(snapshot.Assignments) == 0 {
		return fmt.Errorf("incomplete recorded seed metadata")
	}
	users := make(map[string]string, len(snapshot.Users))
	for _, user := range snapshot.Users {
		if user.Username == "" || users[user.Username] != "" || (user.Role != "teacher" && user.Role != "student") {
			return fmt.Errorf("invalid or duplicate user %q", user.Username)
		}
		users[user.Username] = user.Role
	}
	courses := make(map[seedCourseKey]bool, len(snapshot.Courses))
	for _, c := range snapshot.Courses {
		if c.Title == "" || users[c.Teacher] != "teacher" {
			return fmt.Errorf("invalid course %q", c.Title)
		}
		key := seedCourseKey{c.Teacher, c.Title}
		if courses[key] {
			return fmt.Errorf("duplicate course %q for %s", c.Title, c.Teacher)
		}
		courses[key] = true
		seenStu := map[string]bool{}
		for _, stu := range c.Students {
			if users[stu] != "student" || seenStu[stu] {
				return fmt.Errorf("invalid or duplicate enrollment %q in course %q", stu, c.Title)
			}
			seenStu[stu] = true
		}
	}
	for i, bundle := range snapshot.Assignments {
		if !courses[seedCourseKey{bundle.Assignment.Teacher, bundle.Assignment.CourseTitle}] {
			return fmt.Errorf("assignment %d (%q) references unknown course %q", i, bundle.Assignment.Title, bundle.Assignment.CourseTitle)
		}
		if err := validateRecordedAssignmentBundle(bundle.Assignment, bundle.Submissions, users); err != nil {
			return fmt.Errorf("assignment %d (%q): %w", i, bundle.Assignment.Title, err)
		}
	}
	return nil
}

func validateRecordedAssignmentBundle(assignment RecordedSeedAssignment, submissions []RecordedSeedSubmission, users map[string]string) error {
	if len(submissions) == 0 || !isValidSeedLanguage(assignment.Language) || !assignment.LLMEvaluationEnabled || len(assignment.Tests) == 0 {
		return fmt.Errorf("incomplete recorded seed metadata")
	}
	if users[assignment.Teacher] != "teacher" {
		return fmt.Errorf("missing teacher")
	}
	var rubric []domain.RubricItem
	if err := json.Unmarshal(assignment.Rubric, &rubric); err != nil {
		return err
	}
	rubricTotal := 0
	for _, d := range rubric {
		rubricTotal += d.Weight
	}
	if rubricTotal != 100 {
		return fmt.Errorf("invalid rubric total")
	}
	type attemptKey struct {
		student string
		at      int64
	}
	seenAttempts := map[attemptKey]bool{}
	for _, sub := range submissions {
		ak := attemptKey{student: sub.Student, at: sub.SubmittedAt.UnixNano()}
		if users[sub.Student] != "student" || seenAttempts[ak] || sub.Code == "" || sub.SubmittedAt.IsZero() {
			return fmt.Errorf("invalid submission for %s", sub.Student)
		}
		seenAttempts[ak] = true
		var e domain.Evaluation
		if err := json.Unmarshal(sub.Evaluation, &e); err != nil {
			return err
		}
		resultsValid := e.Execution != nil && (len(e.Execution.Results) == len(assignment.Tests) || (!e.Execution.CompileOK && len(e.Execution.Results) == 0))
		if e.Provider != "deepseek-agent" || e.ModelCalls < 1 || e.Incomplete || e.Status != "graded" || e.DurationMS <= 0 || e.Execution == nil || e.Execution.Language != assignment.Language || e.Execution.Total != len(assignment.Tests) || !resultsValid || len(e.Dimensions) != len(rubric) {
			return fmt.Errorf("%s lacks complete actual evaluation evidence (provider=%s calls=%d status=%s incomplete=%t duration=%d dimensions=%d executionPresent=%t)", sub.Student, e.Provider, e.ModelCalls, e.Status, e.Incomplete, e.DurationMS, len(e.Dimensions), e.Execution != nil)
		}
		total := 0
		for i, d := range e.Dimensions {
			if d.Unscored || d.Key != rubric[i].Key || d.MaxScore != rubric[i].Weight || d.Score < 0 || d.Score > d.MaxScore || d.Evidence == "" {
				return fmt.Errorf("invalid dimension for %s", sub.Student)
			}
			total += d.Score
		}
		if total != e.Total || e.MaxTotal != 100 {
			return fmt.Errorf("incorrect score total for %s", sub.Student)
		}
		if len(sub.AIDetection) > 0 {
			var ai domain.AIDetection
			if err := json.Unmarshal(sub.AIDetection, &ai); err != nil {
				return fmt.Errorf("invalid ai detection json for %s: %w", sub.Student, err)
			}
		}
	}
	return nil
}

// SeedRecordedData replays a validated capture without reevaluating it. Existing
// accounts, courses, submissions, AI detections and teacher reviews are never
// replaced by the snapshot.
func SeedRecordedData(s *MySQLStore, snapshot RecordedSeed) error {
	if err := ValidateRecordedSeed(snapshot); err != nil {
		return err
	}
	return s.db.Transaction(func(tx *gorm.DB) error {
		users := make(map[string]User, len(snapshot.Users))
		for _, item := range snapshot.Users {
			user, err := ensureMockUser(tx, item.Username, item.DisplayName, item.Role)
			if err != nil {
				return err
			}
			if user.Role != item.Role {
				return fmt.Errorf("existing account %s has a different role", item.Username)
			}
			users[item.Username] = user
		}

		courseIDs, err := seedRecordedCourses(tx, snapshot.Courses, users)
		if err != nil {
			return err
		}

		for _, bundle := range snapshot.Assignments {
			source := bundle.Assignment
			courseID := courseIDs[seedCourseKey{source.Teacher, source.CourseTitle}]
			assignment := AssignmentRecord{
				CourseID:             courseID,
				TeacherID:            users[source.Teacher].ID,
				Title:                source.Title,
				Language:             source.Language,
				Description:          source.Description,
				StarterCode:          source.StarterCode,
				ReferenceSolution:    source.ReferenceSolution,
				KnowledgeBase:        source.KnowledgeBase,
				Status:               source.Status,
				MaxSubmissions:       source.MaxSubmissions,
				DueAt:                source.DueAt,
				CreatedAt:            source.CreatedAt,
				RubricJSON:           []byte(source.Rubric),
				LLMEvaluationEnabled: source.LLMEvaluationEnabled,
			}
			if err := tx.Where("teacher_id = ? AND title = ? AND language = ?", assignment.TeacherID, assignment.Title, assignment.Language).FirstOrCreate(&assignment).Error; err != nil {
				return err
			}
			if courseID != 0 && assignment.CourseID == 0 {
				if err := tx.Model(&assignment).Update("course_id", courseID).Error; err != nil {
					return err
				}
			}
			for _, item := range source.Tests {
				test := TestCaseRecord{
					AssignmentID: assignment.ID,
					Name:         item.Name,
					Input:        item.Input,
					Expected:     item.Expected,
					Hidden:       item.Hidden,
					Weight:       item.Weight,
					TimeoutMS:    item.TimeoutMS,
				}
				if err := tx.Where("assignment_id = ? AND name = ?", assignment.ID, test.Name).FirstOrCreate(&test).Error; err != nil {
					return err
				}
			}

			attemptsByStudent := map[string]int{}
			for _, item := range bundle.Submissions {
				attemptsByStudent[item.Student]++
			}
			for _, item := range bundle.Submissions {
				submission := SubmissionRecord{
					AssignmentID:   assignment.ID,
					StudentID:      users[item.Student].ID,
					Code:           item.Code,
					Status:         "graded",
					Progress:       100,
					EvaluationJSON: []byte(item.Evaluation),
					SubmittedAt:    item.SubmittedAt,
				}
				var query *gorm.DB
				if attemptsByStudent[item.Student] > 1 {
					query = tx.Where("assignment_id = ? AND student_id = ? AND submitted_at = ?", assignment.ID, submission.StudentID, item.SubmittedAt)
				} else {
					query = tx.Where("assignment_id = ? AND student_id = ?", assignment.ID, submission.StudentID)
				}
				if err := query.FirstOrCreate(&submission).Error; err != nil {
					return err
				}
				if len(item.AIDetection) > 0 {
					genAt := item.SubmittedAt
					if item.AIDetectionGeneratedAt != nil && !item.AIDetectionGeneratedAt.IsZero() {
						genAt = *item.AIDetectionGeneratedAt
					}
					aiRec := AIDetectionRecord{
						SubmissionID: submission.ID,
						AssignmentID: assignment.ID,
						ResultJSON:   []byte(item.AIDetection),
						GeneratedAt:  genAt,
					}
					if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&aiRec).Error; err != nil {
						return err
					}
				}
			}
		}
		return nil
	})
}
