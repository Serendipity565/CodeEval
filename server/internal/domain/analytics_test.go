package domain

import (
	"testing"
	"time"
)

func TestBuildAssignmentAnalyticsComputesDistributionVarianceAndIssues(t *testing.T) {
	assignment := Assignment{
		ID:       "1",
		Title:    "两数之和",
		Language: "Python",
		Rubric: []RubricItem{
			{Key: "correctness", Name: "功能正确性", Weight: 60},
			{Key: "quality", Name: "代码质量", Weight: 40},
		},
	}
	subs := []Submission{
		{
			ID:     "1",
			Status: "graded",
			Evaluation: &Evaluation{
				Total: 92, MaxTotal: 100,
				Dimensions: []DimensionScore{
					{Key: "correctness", Name: "功能正确性", Score: 60, MaxScore: 60},
					{Key: "quality", Name: "代码质量", Score: 32, MaxScore: 40},
				},
				Analysis: []AnalysisFinding{{Category: "robustness", Severity: "medium", Explanation: "未检查空数组"}},
				Static:   &StaticEvidence{CyclomaticComplexity: 4, MaxNestingDepth: 2, Warnings: []string{"包含 TODO/FIXME，提交可能尚未完成"}},
			},
		},
		{
			ID:     "2",
			Status: "graded",
			Evaluation: &Evaluation{
				Total: 72, MaxTotal: 100,
				Dimensions: []DimensionScore{
					{Key: "correctness", Name: "功能正确性", Score: 48, MaxScore: 60},
					{Key: "quality", Name: "代码质量", Score: 24, MaxScore: 40},
				},
				Analysis: []AnalysisFinding{{Category: "robustness", Severity: "high", Explanation: "边界值处理缺失"}},
				Static:   &StaticEvidence{CyclomaticComplexity: 8, MaxNestingDepth: 4, Warnings: []string{"控制流最大嵌套深度达到 4 层"}},
			},
		},
		{
			ID:     "3",
			Status: "needs_review",
			Evaluation: &Evaluation{
				Total: 60, MaxTotal: 100, Incomplete: true,
				Dimensions: []DimensionScore{
					{Key: "correctness", Name: "功能正确性", Score: 60, MaxScore: 60},
					{Key: "quality", Name: "代码质量", Score: 0, MaxScore: 40, Unscored: true},
				},
			},
		},
	}

	got := BuildAssignmentAnalytics(assignment, 4, subs)
	if got.ExpectedStudents != 4 || got.SubmittedStudents != 3 || got.GradedCount != 2 || got.NeedsReviewCount != 1 {
		t.Fatalf("unexpected counts: %+v", got)
	}
	if got.Mean == nil || *got.Mean != 82 || got.StdDev == nil || *got.StdDev != 10 || got.Variance == nil || *got.Variance != 100 {
		t.Fatalf("unexpected mean/std/var: mean=%v std=%v var=%v", got.Mean, got.StdDev, got.Variance)
	}
	if got.Buckets[2].Count != 1 || got.Buckets[4].Count != 1 {
		t.Fatalf("unexpected buckets: %+v", got.Buckets)
	}
	if len(got.CommonIssues) == 0 || got.CommonIssues[0].Category != "robustness" || got.CommonIssues[0].Count != 2 {
		t.Fatalf("expected top robustness issue with count 2, got %+v", got.CommonIssues)
	}
	if got.Complexity == nil || got.Complexity.AnalyzedCount != 2 || got.Complexity.MeanCyclomatic != 6 || got.Complexity.MaxCyclomatic != 8 {
		t.Fatalf("unexpected complexity summary: %+v", got.Complexity)
	}
}

func TestBuildCourseAnalyticsTracksTrendsAndWeakestDimension(t *testing.T) {
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	assignments := []Assignment{
		{
			ID: "1", Title: "作业一", Language: "C++", DueAt: now,
			Rubric: []RubricItem{{Key: "correctness", Name: "功能正确性", Weight: 60}, {Key: "quality", Name: "代码质量", Weight: 40}},
		},
		{
			ID: "2", Title: "作业二", Language: "C++", DueAt: now.Add(7 * 24 * time.Hour),
			Rubric: []RubricItem{{Key: "correctness", Name: "功能正确性", Weight: 60}, {Key: "quality", Name: "代码质量", Weight: 40}},
		},
	}
	latest := map[string]map[string]Submission{
		"1": {
			"s1": {Status: "graded", Evaluation: &Evaluation{Total: 70, MaxTotal: 100, Dimensions: []DimensionScore{{Key: "correctness", Name: "功能正确性", Score: 54, MaxScore: 60}, {Key: "quality", Name: "代码质量", Score: 16, MaxScore: 40}}}},
			"s2": {Status: "graded", Evaluation: &Evaluation{Total: 90, MaxTotal: 100, Dimensions: []DimensionScore{{Key: "correctness", Name: "功能正确性", Score: 60, MaxScore: 60}, {Key: "quality", Name: "代码质量", Score: 30, MaxScore: 40}}}},
		},
		"2": {
			"s1": {Status: "graded", Evaluation: &Evaluation{Total: 88, MaxTotal: 100, Dimensions: []DimensionScore{{Key: "correctness", Name: "功能正确性", Score: 60, MaxScore: 60}, {Key: "quality", Name: "代码质量", Score: 28, MaxScore: 40}}}},
		},
	}

	got := BuildCourseAnalytics(Course{ID: "c1", Title: "C++ 程序设计"}, 2, assignments, latest)
	if got.GradedAssignmentCount != 2 || len(got.Assignments) != 2 {
		t.Fatalf("unexpected course analytics: %+v", got)
	}
	if got.Assignments[0].Mean == nil || *got.Assignments[0].Mean != 80 || got.Assignments[1].Mean == nil || *got.Assignments[1].Mean != 88 {
		t.Fatalf("unexpected trend means: %+v", got.Assignments)
	}
	// Quality has lower score rate than correctness so it should be sorted first (weakest dimension).
	if len(got.Dimensions) != 2 || got.Dimensions[0].Key != "quality" {
		t.Fatalf("expected weakest dimension first, got %+v", got.Dimensions)
	}
}
