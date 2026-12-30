package store

import (
	"encoding/json"
	"testing"
	"time"

	"codeeval/server/internal/domain"
)

// This minimal test fixture exercises validation only; it is never seeded.
func recordedSeedTestFixture() RecordedSeed {
	now := time.Now().UTC()
	rubric, _ := json.Marshal([]domain.RubricItem{{Key: "correctness", Name: "功能", Weight: 100}})
	evaluation, _ := json.Marshal(domain.Evaluation{
		Provider:   "deepseek-agent",
		ModelCalls: 2,
		Status:     "graded",
		DurationMS: 1200,
		Total:      100,
		MaxTotal:   100,
		Execution: &domain.ExecutionEvidence{
			Language:     "C++",
			CompileOK:    true,
			Total:        1,
			Passed:       1,
			TotalWeight:  1,
			PassedWeight: 1,
			Results:      []domain.TestResult{{Name: "basic", Passed: true}},
		},
		Dimensions: []domain.DimensionScore{{Key: "correctness", Name: "功能", Score: 100, MaxScore: 100, Evidence: "test execution"}},
	})
	return RecordedSeed{
		Version:    1,
		CapturedAt: now,
		Source:     "test",
		Users: []RecordedSeedUser{
			{Username: "teacher01", DisplayName: "教师", Role: "teacher"},
			{Username: "student01", DisplayName: "学生", Role: "student"},
		},
		Courses: []RecordedSeedCourse{
			{SourceID: 1, Teacher: "teacher01", Title: "课程A", Description: "desc", Students: []string{"student01"}},
		},
		Assignments: []RecordedSeedAssignmentBundle{
			{
				Assignment: RecordedSeedAssignment{
					SourceID:             1,
					CourseSourceID:       1,
					CourseTitle:          "课程A",
					Teacher:              "teacher01",
					Title:                "题1",
					Language:             "C++",
					LLMEvaluationEnabled: true,
					Rubric:               rubric,
					Tests:                []domain.TestCase{{Name: "basic", Weight: 1}},
				},
				Submissions: []RecordedSeedSubmission{
					{SourceID: 1, Student: "student01", Code: "int main() {}", SubmittedAt: now, Evaluation: evaluation},
				},
			},
		},
	}
}

func TestRecordedSeedRequiresCompleteActualEvidence(t *testing.T) {
	valid := recordedSeedTestFixture()
	if err := ValidateRecordedSeed(valid); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name   string
		change func(*domain.Evaluation)
	}{
		{"synthetic provider", func(e *domain.Evaluation) { e.Provider = "rules" }},
		{"no model call", func(e *domain.Evaluation) { e.ModelCalls = 0 }},
		{"missing sandbox", func(e *domain.Evaluation) { e.Execution = nil }},
		{"partial tests", func(e *domain.Evaluation) { e.Execution.Total = 0 }},
		{"unscored dimension", func(e *domain.Evaluation) { e.Dimensions[0].Unscored = true }},
		{"incorrect total", func(e *domain.Evaluation) { e.Total = 70 }},
		{"failed", func(e *domain.Evaluation) { e.Status = "failed" }},
	} {
		t.Run(test.name, func(t *testing.T) {
			fixture := recordedSeedTestFixture()
			var e domain.Evaluation
			if err := json.Unmarshal(fixture.Assignments[0].Submissions[0].Evaluation, &e); err != nil {
				t.Fatal(err)
			}
			test.change(&e)
			fixture.Assignments[0].Submissions[0].Evaluation, _ = json.Marshal(e)
			if err := ValidateRecordedSeed(fixture); err == nil {
				t.Fatal("invalid capture accepted")
			}
		})
	}
}

func TestRecordedSeedSupportsMultiLanguageMultiAttemptCompileFailAndAIDetection(t *testing.T) {
	now := time.Now().UTC()
	rubric, _ := json.Marshal([]domain.RubricItem{{Key: "correctness", Name: "功能", Weight: 100}})
	evalPy, _ := json.Marshal(domain.Evaluation{
		Provider: "deepseek-agent", ModelCalls: 2, Status: "graded", DurationMS: 900, Total: 100, MaxTotal: 100,
		Execution:  &domain.ExecutionEvidence{Language: "Python", CompileOK: true, Total: 1, Passed: 1, TotalWeight: 1, PassedWeight: 1, Results: []domain.TestResult{{Name: "basic", Passed: true}}},
		Dimensions: []domain.DimensionScore{{Key: "correctness", Name: "功能", Score: 100, MaxScore: 100, Evidence: "ok"}},
	})
	evalCompileFail, _ := json.Marshal(domain.Evaluation{
		Provider: "deepseek-agent", ModelCalls: 2, Status: "graded", DurationMS: 800, Total: 20, MaxTotal: 100,
		Execution:  &domain.ExecutionEvidence{Language: "C++", CompileOK: false, Total: 1, Passed: 0, TotalWeight: 1, PassedWeight: 0, Results: nil},
		Dimensions: []domain.DimensionScore{{Key: "correctness", Name: "功能", Score: 20, MaxScore: 100, Evidence: "compile error"}},
	})
	rate := 12.5
	aiJSON, _ := json.Marshal(domain.AIDetection{SubmissionID: "1", Status: "estimated", AIRate: &rate, Confidence: 0.9, Summary: "human", Model: "local", ModelCalls: 1, GeneratedAt: now})

	fixture := recordedSeedTestFixture()
	fixture.Assignments = []RecordedSeedAssignmentBundle{
		{
			Assignment: RecordedSeedAssignment{SourceID: 1, CourseSourceID: 1, CourseTitle: "课程A", Teacher: "teacher01", Title: "题1", Language: "Python", LLMEvaluationEnabled: true, Rubric: rubric, Tests: []domain.TestCase{{Name: "basic", Weight: 1}}},
			Submissions: []RecordedSeedSubmission{
				{SourceID: 1, Student: "student01", Code: "print(1)", SubmittedAt: now, Evaluation: evalPy, AIDetection: aiJSON, AIDetectionGeneratedAt: &now},
				{SourceID: 2, Student: "student01", Code: "print(2)", SubmittedAt: now.Add(time.Second), Evaluation: evalPy, AIDetection: aiJSON, AIDetectionGeneratedAt: &now},
			},
		},
		{
			Assignment: RecordedSeedAssignment{SourceID: 2, CourseSourceID: 1, CourseTitle: "课程A", Teacher: "teacher01", Title: "题2", Language: "C++", LLMEvaluationEnabled: true, Rubric: rubric, Tests: []domain.TestCase{{Name: "basic", Weight: 1}}},
			Submissions: []RecordedSeedSubmission{
				{SourceID: 3, Student: "student01", Code: "int main(){ bad }", SubmittedAt: now, Evaluation: evalCompileFail},
			},
		},
	}
	if err := ValidateRecordedSeed(fixture); err != nil {
		t.Fatalf("valid multi-language/multi-attempt seed rejected: %v", err)
	}
}

func TestRecordedSeedRejectsInvalidCourseOrDuplicateAttempt(t *testing.T) {
	badCourse := recordedSeedTestFixture()
	badCourse.Assignments[0].Assignment.CourseTitle = "不存在的课程"
	if err := ValidateRecordedSeed(badCourse); err == nil {
		t.Fatal("unknown course reference accepted")
	}

	dupAttempt := recordedSeedTestFixture()
	dupAttempt.Assignments[0].Submissions = append(dupAttempt.Assignments[0].Submissions, dupAttempt.Assignments[0].Submissions[0])
	if err := ValidateRecordedSeed(dupAttempt); err == nil {
		t.Fatal("duplicate attempt timestamp accepted")
	}

	dupUser := recordedSeedTestFixture()
	dupUser.Users = append(dupUser.Users, dupUser.Users[0])
	if err := ValidateRecordedSeed(dupUser); err == nil {
		t.Fatal("duplicate user accepted")
	}
}
