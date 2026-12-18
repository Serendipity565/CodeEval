package main

import (
	"context"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"codeeval/server/internal/domain"
	"codeeval/server/internal/evaluator"
)

func testDatasetForStats() *Dataset {
	rubric := []domain.RubricItem{
		{Key: "correctness", Name: "功能正确性", Weight: 45},
		{Key: "robustness", Name: "鲁棒性", Weight: 20},
		{Key: "quality", Name: "代码质量", Weight: 20},
		{Key: "efficiency", Name: "算法效率", Weight: 15},
	}
	return &Dataset{
		RootDir: "/tmp/test",
		Order:   []string{"A01"},
		Assignments: map[string]BenchmarkAssignment{
			"A01": {ID: "A01", Title: "两数之和", Language: "C++", Rubric: rubric},
		},
		Samples: []SampleSpec{
			{SampleID: "S001", AssignmentID: "A01", Language: "C++", Split: "formal", RepeatTarget: true},
			{SampleID: "S002", AssignmentID: "A01", Language: "C++", Split: "formal", RepeatTarget: false},
		},
	}
}

func makeEval(provider string, funcScore, robScore, qualScore, effScore int) *domain.Evaluation {
	total := funcScore + robScore + qualScore + effScore
	return &domain.Evaluation{
		Provider: provider,
		Status:   "graded",
		Total:    total,
		MaxTotal: 100,
		Dimensions: []domain.DimensionScore{
			{Key: "correctness", Name: "功能正确性", Score: funcScore, MaxScore: 45, Verified: true, EvidenceType: "execution"},
			{Key: "robustness", Name: "鲁棒性", Score: robScore, MaxScore: 20, EvidenceType: "llm_inference"},
			{Key: "quality", Name: "代码质量", Score: qualScore, MaxScore: 20, EvidenceType: "static"},
			{Key: "efficiency", Name: "算法效率", Score: effScore, MaxScore: 15, EvidenceType: "llm_inference"},
		},
	}
}

func TestStatsAccuracyB0RepeatabilityAndPercentiles(t *testing.T) {
	ds := testDatasetForStats()
	now := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)

	// B0: only correctness scored (45 and 30), others unscored & Incomplete=true
	b0s1 := &domain.Evaluation{
		Provider: "rules", Status: "needs_review", Incomplete: true, Total: 45, MaxTotal: 100,
		Dimensions: []domain.DimensionScore{
			{Key: "correctness", Name: "功能正确性", Score: 45, MaxScore: 45, Verified: true, EvidenceType: "execution"},
			{Key: "robustness", Name: "鲁棒性", Unscored: true, MaxScore: 20},
			{Key: "quality", Name: "代码质量", Unscored: true, MaxScore: 20},
			{Key: "efficiency", Name: "算法效率", Unscored: true, MaxScore: 15},
		},
	}
	b0s2 := &domain.Evaluation{
		Provider: "rules", Status: "needs_review", Incomplete: true, Total: 30, MaxTotal: 100,
		Dimensions: []domain.DimensionScore{
			{Key: "correctness", Name: "功能正确性", Score: 30, MaxScore: 45, Verified: true, EvidenceType: "execution"},
			{Key: "robustness", Name: "鲁棒性", Unscored: true, MaxScore: 20},
			{Key: "quality", Name: "代码质量", Unscored: true, MaxScore: 20},
			{Key: "efficiency", Name: "算法效率", Unscored: true, MaxScore: 15},
		},
	}

	runs := map[RunKey]RunRecord{
		{SampleID: "S001", Arm: "B0", RunIndex: 1}: {SampleID: "S001", AssignmentID: "A01", Language: "C++", Arm: "B0", RunIndex: 1, Timestamp: now, SandboxMS: 1000, EndToEndMS: 1000, Success: true, ErrorKind: "none", Evaluation: b0s1},
		{SampleID: "S002", Arm: "B0", RunIndex: 1}: {SampleID: "S002", AssignmentID: "A01", Language: "C++", Arm: "B0", RunIndex: 1, Timestamp: now, SandboxMS: 2000, EndToEndMS: 2000, Success: true, ErrorKind: "none", Evaluation: b0s2},

		// B1: S001=90 (run1), 94 (run2, retry), 92 (run3); S002=70 (run1)
		{SampleID: "S001", Arm: "B1", RunIndex: 1}: {SampleID: "S001", AssignmentID: "A01", Language: "C++", Arm: "B1", RunIndex: 1, Timestamp: now, SandboxMS: 1000, Stage2MS: 3000, LLMMS: 3000, EndToEndMS: 4000, Stage2Calls: 1, ModelCalls: 1, Success: true, ErrorKind: "none", Evaluation: makeEval(evaluator.SingleStageProvider, 45, 15, 15, 15)},
		{SampleID: "S001", Arm: "B1", RunIndex: 2}: {SampleID: "S001", AssignmentID: "A01", Language: "C++", Arm: "B1", RunIndex: 2, Timestamp: now, SandboxMS: 1000, Stage2MS: 5000, LLMMS: 5000, EndToEndMS: 6000, Stage2Calls: 2, ModelCalls: 2, RetryOccurred: true, Success: true, ErrorKind: "none", Evaluation: makeEval(evaluator.SingleStageProvider, 45, 19, 15, 15)},
		{SampleID: "S001", Arm: "B1", RunIndex: 3}: {SampleID: "S001", AssignmentID: "A01", Language: "C++", Arm: "B1", RunIndex: 3, Timestamp: now, SandboxMS: 1000, Stage2MS: 4000, LLMMS: 4000, EndToEndMS: 5000, Stage2Calls: 1, ModelCalls: 1, Success: true, ErrorKind: "none", Evaluation: makeEval(evaluator.SingleStageProvider, 45, 17, 15, 15)},
		{SampleID: "S002", Arm: "B1", RunIndex: 1}: {SampleID: "S002", AssignmentID: "A01", Language: "C++", Arm: "B1", RunIndex: 1, Timestamp: now, SandboxMS: 2000, Stage2MS: 6000, LLMMS: 6000, EndToEndMS: 8000, Stage2Calls: 1, ModelCalls: 1, Success: true, ErrorKind: "none", Evaluation: makeEval(evaluator.SingleStageProvider, 30, 15, 15, 10)},

		// B2: S001=92 (all 3 runs identical -> 0 variance); S002 format failure
		{SampleID: "S001", Arm: "B2", RunIndex: 1}: {SampleID: "S001", AssignmentID: "A01", Language: "C++", Arm: "B2", RunIndex: 1, Timestamp: now, SandboxMS: 1000, Stage1MS: 2000, Stage2MS: 3000, LLMMS: 5000, EndToEndMS: 6000, Stage1Calls: 1, Stage2Calls: 1, ModelCalls: 2, Success: true, ErrorKind: "none", Evaluation: makeEval("deepseek-agent", 45, 17, 15, 15)},
		{SampleID: "S001", Arm: "B2", RunIndex: 2}: {SampleID: "S001", AssignmentID: "A01", Language: "C++", Arm: "B2", RunIndex: 2, Timestamp: now, SandboxMS: 1000, Stage1MS: 2000, Stage2MS: 3000, LLMMS: 5000, EndToEndMS: 6000, Stage1Calls: 1, Stage2Calls: 1, ModelCalls: 2, Success: true, ErrorKind: "none", Evaluation: makeEval("deepseek-agent", 45, 17, 15, 15)},
		{SampleID: "S001", Arm: "B2", RunIndex: 3}: {SampleID: "S001", AssignmentID: "A01", Language: "C++", Arm: "B2", RunIndex: 3, Timestamp: now, SandboxMS: 1000, Stage1MS: 2000, Stage2MS: 3000, LLMMS: 5000, EndToEndMS: 6000, Stage1Calls: 1, Stage2Calls: 1, ModelCalls: 2, Success: true, ErrorKind: "none", Evaluation: makeEval("deepseek-agent", 45, 17, 15, 15)},
		{SampleID: "S002", Arm: "B2", RunIndex: 1}: {SampleID: "S002", AssignmentID: "A01", Language: "C++", Arm: "B2", RunIndex: 1, Timestamp: now, SandboxMS: 2000, Stage1Calls: 2, ModelCalls: 2, RetryOccurred: true, Success: false, ErrorKind: "format_validation", ErrorMessage: "bad json"},
	}

	ratings := map[string][]domain.ExpertRating{
		"S001": {{
			ID: "1", ExpertName: "ExpertA", Total: 92, MaxTotal: 100, CreatedAt: now,
			Dimensions: []domain.HumanScore{
				{Key: "correctness", Name: "功能正确性", Score: 45, MaxScore: 45},
				{Key: "robustness", Name: "鲁棒性", Score: 17, MaxScore: 20},
				{Key: "quality", Name: "代码质量", Score: 15, MaxScore: 20},
				{Key: "efficiency", Name: "算法效率", Score: 15, MaxScore: 15},
			},
		}},
		"S002": {{
			ID: "2", ExpertName: "ExpertA", Total: 62, MaxTotal: 100, CreatedAt: now,
			Dimensions: []domain.HumanScore{
				{Key: "correctness", Name: "功能正确性", Score: 30, MaxScore: 45},
				{Key: "robustness", Name: "鲁棒性", Score: 12, MaxScore: 20},
				{Key: "quality", Name: "代码质量", Score: 12, MaxScore: 20},
				{Key: "efficiency", Name: "算法效率", Score: 8, MaxScore: 15},
			},
		}},
	}

	rep := buildBenchmarkReport(ds, runs, ratings, []string{"B0", "B1", "B2"}, "formal")

	// B0 must never produce a zero-filled TotalMetrics; functionality MAE = 0, dim coverage = 25%.
	b0 := rep.Arms["B0"]
	if b0.TotalMetrics != nil || b0.ValidTotalCoverageRate != 0 {
		t.Fatalf("B0 must not compute total score metrics: %+v", b0)
	}
	assertNear(t, "B0 dim coverage", b0.ScoredDimensionCoverageRate, 0.25)
	if b0.FunctionalityMetrics == nil {
		t.Fatal("B0 functionality metrics missing")
	}
	assertNear(t, "B0 func raw MAE", b0.FunctionalityMetrics.RawMAE, 0)

	// B1: diffs are |90-92|=2 and |70-62|=8 -> MAE=5, RMSE=sqrt((4+64)/2)=sqrt(34), within-5=0.5.
	b1 := rep.Arms["B1"]
	assertNear(t, "B1 MAE", b1.TotalMetrics.MeanAbsoluteError, 5)
	assertNear(t, "B1 RMSE", b1.TotalMetrics.RootMeanSquaredError, math.Sqrt(34))
	assertNear(t, "B1 within5", b1.TotalMetrics.WithinFivePointsRate, 0.5)
	assertNear(t, "B1 first-try format fail", b1.Reliability.FirstTryFormatFailRate, 0.25)
	assertNear(t, "B1 final format fail", b1.Reliability.FinalFormatFailRate, 0)
	// Repeatability on S001: [90, 94, 92] -> mean=92, sampleSD=2, range=4.
	assertNear(t, "B1 repeat sampleSD", b1.Repeatability.MeanSampleSD, 2)
	assertNear(t, "B1 repeat range", b1.Repeatability.MeanRange, 4)
	// E2E durations for B1: [4000, 5000, 6000, 8000] ms -> P50 = 5.5s, P95 = 7.7s.
	assertNear(t, "B1 P50", b1.Latency.EndToEnd.P50S, 5.5)
	assertNear(t, "B1 P95", b1.Latency.EndToEnd.P95S, 7.7)

	// B2: 1/4 runs failed format validation -> final format fail = 25%; common valid set has S001 only (MAE=0 for B2, 2 for B1).
	b2 := rep.Arms["B2"]
	assertNear(t, "B2 final format fail", b2.Reliability.FinalFormatFailRate, 0.25)
	assertNear(t, "B2 repeat zero variance", b2.Repeatability.ZeroVarianceRate, 1.0)
	if rep.CommonValidCount != 1 {
		t.Fatalf("expected 1 common valid sample, got %d", rep.CommonValidCount)
	}
	assertNear(t, "common B1 MAE", rep.CommonValidArms["B1"].TotalMetrics.MeanAbsoluteError, 2)
	assertNear(t, "common B2 MAE", rep.CommonValidArms["B2"].TotalMetrics.MeanAbsoluteError, 0)

	// Verify markdown rendering & file export cleanly succeed.
	outDir := t.TempDir()
	if err := writeBenchmarkOutputs(outDir, ds, rep, []string{"B0", "B1", "B2"}); err != nil {
		t.Fatalf("writeBenchmarkOutputs: %v", err)
	}
	mdBytes, err := os.ReadFile(filepath.Join(outDir, "summary.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(mdBytes), "B1 ∩ B2 共同有效样本集对比") || !strings.Contains(string(mdBytes), "P50 / P95") {
		t.Fatalf("summary.md missing expected sections:\n%s", string(mdBytes))
	}
}

type fakeBenchEval struct {
	sandboxCalls int
	b1Calls      int
	b2Calls      int
	failB1Once   bool
}

func (f *fakeBenchEval) RunSandbox(_ context.Context, _ domain.Assignment, _ string) (*domain.ExecutionEvidence, int64, error) {
	f.sandboxCalls++
	return &domain.ExecutionEvidence{Language: "C++", CompileOK: true, Passed: 6, Total: 6, PassedWeight: 12, TotalWeight: 12}, 500, nil
}
func (f *fakeBenchEval) EvaluateB0(_ domain.Assignment, _ string, exec *domain.ExecutionEvidence) evaluator.BenchmarkRunDetail {
	ev := domain.Evaluation{Provider: "rules", Incomplete: true, Status: "needs_review", Total: 45, MaxTotal: 100, Execution: exec}
	return evaluator.BenchmarkRunDetail{Evaluation: ev}
}
func (f *fakeBenchEval) EvaluateB1(_ context.Context, _ domain.Assignment, _ string, _ *domain.ExecutionEvidence) (evaluator.BenchmarkRunDetail, error) {
	f.b1Calls++
	if f.failB1Once && f.b1Calls == 1 {
		return evaluator.BenchmarkRunDetail{Stage2Calls: 2}, &evaluator.ModelOutputError{Err: errors.New("bad json")}
	}
	ev := *makeEval(evaluator.SingleStageProvider, 45, 18, 17, 15)
	return evaluator.BenchmarkRunDetail{Evaluation: ev, Stage2MS: 1200, Stage2Calls: 1, LLMMS: 1200}, nil
}
func (f *fakeBenchEval) EvaluateB2(_ context.Context, _ domain.Assignment, _ string, _ *domain.ExecutionEvidence) (evaluator.BenchmarkRunDetail, error) {
	f.b2Calls++
	ev := *makeEval("deepseek-agent", 45, 18, 18, 15)
	return evaluator.BenchmarkRunDetail{Evaluation: ev, Stage1MS: 1000, Stage2MS: 1100, Stage1Calls: 1, Stage2Calls: 1, LLMMS: 2100}, nil
}

func TestRunnerSandboxCacheAndResume(t *testing.T) {
	ds := testDatasetForStats()
	outDir := t.TempDir()
	fake := &fakeBenchEval{failB1Once: true}

	// First run: 2 samples; S001 is repeat target (3 runs for B1/B2), S002 gets 1 run.
	err := runBenchmark(context.Background(), ds, fake, RunOptions{
		Arms: []string{"B0", "B1", "B2"}, Repeat: 3, Split: "formal", Concurrency: 1, OutDir: outDir,
	})
	if err != nil {
		t.Fatal(err)
	}
	if fake.sandboxCalls != 2 || fake.b1Calls != 4 || fake.b2Calls != 4 {
		t.Fatalf("unexpected call counts: sandbox=%d b1=%d b2=%d", fake.sandboxCalls, fake.b1Calls, fake.b2Calls)
	}

	// Second run with RetryFailed=true: sandbox cached (0 calls), only the 1 failed B1 run retries!
	err = runBenchmark(context.Background(), ds, fake, RunOptions{
		Arms: []string{"B0", "B1", "B2"}, Repeat: 3, Split: "formal", Concurrency: 1, OutDir: outDir, RetryFailed: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if fake.sandboxCalls != 2 || fake.b1Calls != 5 || fake.b2Calls != 4 {
		t.Fatalf("resume did not skip completed runs properly: sandbox=%d b1=%d b2=%d", fake.sandboxCalls, fake.b1Calls, fake.b2Calls)
	}
}

func TestFlexibleDatasetFilesAndMultiTrialIsolation(t *testing.T) {
	dir := t.TempDir()
	assignFile := filepath.Join(dir, "custom_assignments.json")
	samplesFile := filepath.Join(dir, "batch_2_samples.csv")
	codeDir := filepath.Join(dir, "my_codes")
	if err := os.MkdirAll(codeDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(codeDir, "s1.cpp"), []byte("int main(){return 0;}\n"), 0644); err != nil {
		t.Fatal(err)
	}
	assignJSON := `[{"id":"A1","title":"T1","language":"C++","description":"desc","rubric":[{"key":"correctness","name":"功能正确性","weight":100}]}]`
	if err := os.WriteFile(assignFile, []byte(assignJSON), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(samplesFile, []byte("sample_id,assignment_id,code_file\nS1,A1,s1.cpp\n"), 0644); err != nil {
		t.Fatal(err)
	}

	// 1. Per-file explicit mode
	ds, err := loadDatasetFromSource(DatasetSource{
		AssignmentsFile: assignFile,
		SamplesFile:     samplesFile,
		CodeDir:         codeDir,
	})
	if err != nil {
		t.Fatalf("loadDatasetFromSource per-file failed: %v", err)
	}
	if len(ds.Samples) != 1 || ds.Samples[0].Code != "int main(){return 0;}\n" || ds.AssignmentsFile != assignFile || ds.SamplesFile != samplesFile {
		t.Fatalf("unexpected per-file dataset: %+v", ds)
	}

	// 2. Single-file JSON bundle mode (with inline code & inline ratings)
	bundleFile := filepath.Join(dir, "trial_bundle.json")
	bundleJSON := `{"assignments":[{"id":"A1","title":"T1","language":"C++","description":"desc","rubric":[{"key":"correctness","name":"功能正确性","weight":100}]}],"samples":[{"sampleId":"S1","assignmentId":"A1","code":"int main(){return 0;}"}],"ratings":[{"sampleId":"S1","expertName":"ExpertA","scores":{"correctness":95}}]}`
	if err := os.WriteFile(bundleFile, []byte(bundleJSON), 0644); err != nil {
		t.Fatal(err)
	}
	bds, err := loadDatasetFromSource(DatasetSource{DataFile: bundleFile})
	if err != nil {
		t.Fatalf("loadDatasetFromSource bundle failed: %v", err)
	}
	if bds.DataFile != bundleFile || len(bds.Samples) != 1 || len(bds.InlineRatings["S1"]) != 1 || bds.InlineRatings["S1"][0].Total != 95 {
		t.Fatalf("unexpected bundle dataset: %+v", bds)
	}

	// 3. Multi-trial output resolution + shared sandbox cache across two trials
	now := time.Date(2026, 12, 18, 17, 5, 6, 0, time.UTC)
	out1, exp1 := resolveOutDir(ds, "", "trial-1", false, now)
	out2, exp2 := resolveOutDir(ds, "", "", true, now)
	if exp1 != "trial-1" || filepath.Base(out1) != "trial-1" {
		t.Fatalf("unexpected exp1: out=%s exp=%s", out1, exp1)
	}
	if exp2 != "run-20261218-170506" || out1 == out2 {
		t.Fatalf("unexpected new-run out2: out=%s exp=%s", out2, exp2)
	}

	sharedCache := filepath.Join(dir, "shared_sandbox.jsonl")
	fake := &fakeBenchEval{}
	if err := runBenchmark(context.Background(), ds, fake, RunOptions{
		Arms: []string{"B0"}, Repeat: 1, Split: "all", Concurrency: 1, OutDir: out1, SandboxCacheFile: sharedCache,
	}); err != nil {
		t.Fatal(err)
	}
	if err := runBenchmark(context.Background(), ds, fake, RunOptions{
		Arms: []string{"B0"}, Repeat: 1, Split: "all", Concurrency: 1, OutDir: out2, SandboxCacheFile: sharedCache,
	}); err != nil {
		t.Fatal(err)
	}
	if fake.sandboxCalls != 1 {
		t.Fatalf("expected shared sandbox cache to avoid re-running sandbox in trial 2, got %d calls", fake.sandboxCalls)
	}
}

func assertNear(t *testing.T, label string, got, want float64) {
	t.Helper()
	if math.IsNaN(got) || math.IsInf(got, 0) || math.Abs(got-want) > 1e-6 {
		t.Errorf("%s: got %.6f, want %.6f", label, got, want)
	}
}
