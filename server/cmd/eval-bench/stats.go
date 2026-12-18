package main

import (
	"math"
	"sort"
	"strings"
	"time"

	"codeeval/server/internal/domain"
	"codeeval/server/internal/evaluator"
)

type BenchmarkReport struct {
	GeneratedAt         time.Time                         `json:"generatedAt"`
	ExperimentName      string                            `json:"experimentName,omitempty"`
	DatasetDir          string                            `json:"datasetDir,omitempty"`
	DataFile            string                            `json:"dataFile,omitempty"`
	AssignmentsFile     string                            `json:"assignmentsFile,omitempty"`
	SamplesFile         string                            `json:"samplesFile,omitempty"`
	RatingsFile         string                            `json:"ratingsFile,omitempty"`
	SampleCount         int                               `json:"sampleCount"`
	RatedSampleCount    int                               `json:"ratedSampleCount"`
	RepeatSampleCount   int                               `json:"repeatSampleCount"`
	CommonValidCount    int                               `json:"commonValidCount"`
	Arms                map[string]*ArmSummary            `json:"arms"`
	CommonValidArms     map[string]*ArmSummary            `json:"commonValidArms,omitempty"`
	ByAssignment        map[string]map[string]*ArmSummary `json:"byAssignment,omitempty"`
	ByLanguage          map[string]map[string]*ArmSummary `json:"byLanguage,omitempty"`
	InterRater          *InterRaterSummary                `json:"interRater,omitempty"`
	PerSampleRows       []PerSampleComparisonRow          `json:"perSampleRows"`
	RepeatabilityDetail []RepeatabilitySampleRow          `json:"repeatabilityDetail"`
}

type ArmSummary struct {
	Arm                         string                      `json:"arm"`
	TotalSamples                int                         `json:"totalSamples"`
	Run1Attempted               int                         `json:"run1Attempted"`
	Run1Succeeded               int                         `json:"run1Succeeded"`
	ValidTotalCoverageRate      float64                     `json:"validTotalCoverageRate"`
	ScoredDimensionCoverageRate float64                     `json:"scoredDimensionCoverageRate"`
	PairedCount                 int                         `json:"pairedCount"`
	TotalMetrics                *domain.ComparisonMetrics   `json:"totalMetrics"`
	FunctionalityMetrics        *DimensionAggregateMetrics  `json:"functionalityMetrics,omitempty"`
	DimensionMetrics            []DimensionAggregateMetrics `json:"dimensionMetrics,omitempty"`
	Reliability                 ReliabilityMetrics          `json:"reliability"`
	Repeatability               *RepeatabilitySummary       `json:"repeatability,omitempty"`
	Latency                     LatencySummary              `json:"latency"`
}

type DimensionAggregateMetrics struct {
	CanonicalKey       string  `json:"canonicalKey"`
	DisplayName        string  `json:"displayName"`
	PairedCount        int     `json:"pairedCount"`
	RawAIMean          float64 `json:"rawAiMean"`
	RawExpertMean      float64 `json:"rawExpertMean"`
	RawMAE             float64 `json:"rawMae"`
	RawRMSE            float64 `json:"rawRmse"`
	RawBias            float64 `json:"rawBias"`
	NormAIMean         float64 `json:"normAiMean"`
	NormAIStdDev       float64 `json:"normAiStdDev"`
	NormExpertMean     float64 `json:"normExpertMean"`
	NormExpertStdDev   float64 `json:"normExpertStdDev"`
	NormMAE            float64 `json:"normMae"`
	NormRMSE           float64 `json:"normRmse"`
	NormBias           float64 `json:"normBias"`
	WithinFiveNormRate float64 `json:"withinFiveNormRate"`
}

type ReliabilityMetrics struct {
	AllRunsAttempted       int            `json:"allRunsAttempted"`
	AllRunsSucceeded       int            `json:"allRunsSucceeded"`
	FirstTryFormatFailures int            `json:"firstTryFormatFailures"`
	FirstTryFormatFailRate float64        `json:"firstTryFormatFailRate"`
	FinalFormatFailures    int            `json:"finalFormatFailures"`
	FinalFormatFailRate    float64        `json:"finalFormatFailRate"`
	TotalFailureRate       float64        `json:"totalFailureRate"`
	MeanModelCalls         float64        `json:"meanModelCalls"`
	ErrorBreakdown         map[string]int `json:"errorBreakdown"`
}

type RepeatabilitySummary struct {
	SampleCount      int     `json:"sampleCount"`
	RunsPerSample    int     `json:"runsPerSample"`
	MeanPopSD        float64 `json:"meanPopSd"`
	MeanSampleSD     float64 `json:"meanSampleSd"`
	MaxSampleSD      float64 `json:"maxSampleSd"`
	MeanRange        float64 `json:"meanRange"`
	MaxRange         float64 `json:"maxRange"`
	ZeroVarianceRate float64 `json:"zeroVarianceRate"`
}

type RepeatabilitySampleRow struct {
	SampleID     string    `json:"sampleId"`
	AssignmentID string    `json:"assignmentId"`
	Language     string    `json:"language"`
	Arm          string    `json:"arm"`
	Scores       []float64 `json:"scores"`
	Mean         float64   `json:"mean"`
	PopSD        float64   `json:"popSd"`
	SampleSD     float64   `json:"sampleSd"`
	Range        float64   `json:"range"`
}

type LatencyStats struct {
	Count int     `json:"count"`
	MeanS float64 `json:"meanSeconds"`
	P50S  float64 `json:"p50Seconds"`
	P95S  float64 `json:"p95Seconds"`
}

type LatencySummary struct {
	Sandbox  LatencyStats `json:"sandbox"`
	Stage1   LatencyStats `json:"stage1"`
	Stage2   LatencyStats `json:"stage2"`
	LLM      LatencyStats `json:"llm"`
	EndToEnd LatencyStats `json:"endToEnd"`
}

type InterRaterSummary struct {
	PairedSamples        int     `json:"pairedSamples"`
	MAE                  float64 `json:"mae"`
	RMSE                 float64 `json:"rmse"`
	MeanAbsDiff          float64 `json:"meanAbsDiff"`
	WithinFivePointsRate float64 `json:"withinFivePointsRate"`
}

type PerSampleComparisonRow struct {
	SampleID      string   `json:"sampleId"`
	AssignmentID  string   `json:"assignmentId"`
	Language      string   `json:"language"`
	ExpertTotal   *float64 `json:"expertTotal,omitempty"`
	ExpertFunc    *float64 `json:"expertFunc,omitempty"`
	B0Func        *int     `json:"b0Func,omitempty"`
	B0FuncDiff    *float64 `json:"b0FuncDiff,omitempty"`
	B1Total       *float64 `json:"b1Total,omitempty"`
	B1Diff        *float64 `json:"b1Diff,omitempty"`
	B1Status      string   `json:"b1Status"`
	B2Total       *float64 `json:"b2Total,omitempty"`
	B2Diff        *float64 `json:"b2Diff,omitempty"`
	B2Status      string   `json:"b2Status"`
	SandboxPassed string   `json:"sandboxPassed"`
}

func armProvider(arm string) string {
	switch arm {
	case "B0":
		return "rules"
	case "B1":
		return evaluator.SingleStageProvider
	case "B2":
		return "deepseek-agent"
	default:
		return arm
	}
}

func buildBenchmarkReport(ds *Dataset, runs map[RunKey]RunRecord, ratings map[string][]domain.ExpertRating, arms []string, split string) *BenchmarkReport {
	samples := filterSamplesBySplit(ds.Samples, split)
	ratedCount, repeatCount := 0, 0
	for _, s := range samples {
		if len(ratings[s.SampleID]) > 0 {
			ratedCount++
		}
		if s.RepeatTarget {
			repeatCount++
		}
	}

	report := &BenchmarkReport{
		GeneratedAt:       time.Now().UTC(),
		ExperimentName:    ds.ExperimentName,
		DatasetDir:        ds.RootDir,
		DataFile:          ds.DataFile,
		AssignmentsFile:   ds.AssignmentsFile,
		SamplesFile:       ds.SamplesFile,
		RatingsFile:       ds.RatingsFile,
		SampleCount:       len(samples),
		RatedSampleCount:  ratedCount,
		RepeatSampleCount: repeatCount,
		Arms:              map[string]*ArmSummary{},
		ByAssignment:      map[string]map[string]*ArmSummary{},
		ByLanguage:        map[string]map[string]*ArmSummary{},
	}

	// Build each arm on all samples.
	for _, arm := range arms {
		summary, repRows := computeArmSummary(ds, samples, runs, ratings, arm, nil)
		report.Arms[arm] = summary
		report.RepeatabilityDetail = append(report.RepeatabilityDetail, repRows...)
	}

	// Build B1 ∩ B2 Common Valid Set comparison (only when both B1 and B2 exist).
	commonSet := computeCommonValidSet(samples, runs, ratings)
	report.CommonValidCount = len(commonSet)
	if len(commonSet) > 0 {
		report.CommonValidArms = map[string]*ArmSummary{}
		for _, arm := range arms {
			if arm == "B1" || arm == "B2" {
				s, _ := computeArmSummary(ds, samples, runs, ratings, arm, commonSet)
				report.CommonValidArms[arm] = s
			}
		}
	}

	// Per-assignment breakdown.
	byAssign := map[string][]SampleSpec{}
	for _, s := range samples {
		byAssign[s.AssignmentID] = append(byAssign[s.AssignmentID], s)
	}
	for assignID, subset := range byAssign {
		report.ByAssignment[assignID] = map[string]*ArmSummary{}
		for _, arm := range arms {
			s, _ := computeArmSummary(ds, subset, runs, ratings, arm, nil)
			report.ByAssignment[assignID][arm] = s
		}
	}

	// Per-language breakdown.
	byLang := map[string][]SampleSpec{}
	for _, s := range samples {
		byLang[s.Language] = append(byLang[s.Language], s)
	}
	for lang, subset := range byLang {
		report.ByLanguage[lang] = map[string]*ArmSummary{}
		for _, arm := range arms {
			s, _ := computeArmSummary(ds, subset, runs, ratings, arm, nil)
			report.ByLanguage[lang][arm] = s
		}
	}

	report.InterRater = computeInterRater(samples, ratings)
	report.PerSampleRows = buildPerSampleRows(ds, samples, runs, ratings)
	sort.Slice(report.RepeatabilityDetail, func(i, j int) bool {
		if report.RepeatabilityDetail[i].Arm != report.RepeatabilityDetail[j].Arm {
			return report.RepeatabilityDetail[i].Arm < report.RepeatabilityDetail[j].Arm
		}
		return report.RepeatabilityDetail[i].SampleID < report.RepeatabilityDetail[j].SampleID
	})
	return report
}

func computeCommonValidSet(samples []SampleSpec, runs map[RunKey]RunRecord, ratings map[string][]domain.ExpertRating) map[string]bool {
	out := map[string]bool{}
	for _, s := range samples {
		if len(ratings[s.SampleID]) == 0 {
			continue
		}
		r1, ok1 := runs[RunKey{SampleID: s.SampleID, Arm: "B1", RunIndex: 1}]
		r2, ok2 := runs[RunKey{SampleID: s.SampleID, Arm: "B2", RunIndex: 1}]
		if ok1 && ok2 && r1.Success && r2.Success && r1.Evaluation != nil && r2.Evaluation != nil && !r1.Evaluation.Incomplete && !r2.Evaluation.Incomplete {
			out[s.SampleID] = true
		}
	}
	return out
}

func computeArmSummary(ds *Dataset, samples []SampleSpec, runs map[RunKey]RunRecord, ratings map[string][]domain.ExpertRating, arm string, sampleFilter map[string]bool) (*ArmSummary, []RepeatabilitySampleRow) {
	summary := &ArmSummary{
		Arm:          arm,
		TotalSamples: len(samples),
		Reliability:  ReliabilityMetrics{ErrorBreakdown: map[string]int{}},
	}
	if sampleFilter != nil {
		summary.TotalSamples = 0
		for _, s := range samples {
			if sampleFilter[s.SampleID] {
				summary.TotalSamples++
			}
		}
	}

	// Build submissions per assignment so we can call domain.BuildComparisonWithProviders
	// directly and aggregate across assignments via domain.SummarizeComparisonPairs.
	subsByAssign := map[string][]domain.Submission{}
	var sandboxMS, stage1MS, stage2MS, llmMS, e2eMS []float64
	totalModelCalls := 0
	scoredDimSum, totalDimSum := 0, 0
	b0FuncPairs := []domain.ComparisonPair{}
	b0FuncRawAI, b0FuncRawExp := []float64{}, []float64{}

	sampleSet := map[string]SampleSpec{}
	for _, s := range samples {
		if sampleFilter != nil && !sampleFilter[s.SampleID] {
			continue
		}
		sampleSet[s.SampleID] = s
		rec, exists := runs[RunKey{SampleID: s.SampleID, Arm: arm, RunIndex: 1}]
		if !exists {
			continue
		}
		summary.Run1Attempted++
		if rec.Success && rec.Evaluation != nil {
			summary.Run1Succeeded++
			if arm != "B0" && !rec.Evaluation.Incomplete {
				subsByAssign[s.AssignmentID] = append(subsByAssign[s.AssignmentID], domain.Submission{
					ID:           s.SampleID,
					AssignmentID: s.AssignmentID,
					StudentID:    s.SampleID,
					StudentName:  s.SampleID,
					Status:       rec.Evaluation.Status,
					SubmittedAt:  rec.Timestamp,
					Evaluation:   rec.Evaluation,
				})
			}
			for _, d := range rec.Evaluation.Dimensions {
				totalDimSum++
				if !d.Unscored {
					scoredDimSum++
				}
			}
			if arm == "B0" {
				if pair, rawAI, rawExp, ok := buildB0FunctionalityPair(ds.Assignments[s.AssignmentID], s.SampleID, rec.Evaluation, ratings[s.SampleID]); ok {
					b0FuncPairs = append(b0FuncPairs, pair)
					b0FuncRawAI = append(b0FuncRawAI, rawAI)
					b0FuncRawExp = append(b0FuncRawExp, rawExp)
				}
			}
		}
	}

	// Collect all runs (including repeats) for reliability and latency statistics.
	repeatBuckets := map[string][]RunRecord{}
	for key, rec := range runs {
		if key.Arm != arm {
			continue
		}
		s, ok := sampleSet[key.SampleID]
		if !ok {
			continue
		}
		summary.Reliability.AllRunsAttempted++
		totalModelCalls += rec.ModelCalls
		if rec.Success {
			summary.Reliability.AllRunsSucceeded++
			sandboxMS = append(sandboxMS, float64(rec.SandboxMS))
			stage1MS = append(stage1MS, float64(rec.Stage1MS))
			stage2MS = append(stage2MS, float64(rec.Stage2MS))
			llmMS = append(llmMS, float64(rec.LLMMS))
			e2eMS = append(e2eMS, float64(rec.EndToEndMS))
			if s.RepeatTarget && arm != "B0" && rec.Evaluation != nil && !rec.Evaluation.Incomplete {
				repeatBuckets[s.SampleID] = append(repeatBuckets[s.SampleID], rec)
			}
		} else {
			summary.Reliability.ErrorBreakdown[rec.ErrorKind]++
			if rec.ErrorKind == "format_validation" || rec.ErrorKind == "truncated" {
				summary.Reliability.FinalFormatFailures++
			}
		}
		if rec.RetryOccurred || rec.ErrorKind == "format_validation" || rec.ErrorKind == "truncated" {
			summary.Reliability.FirstTryFormatFailures++
		}
	}

	if summary.Run1Attempted > 0 {
		if arm == "B0" {
			summary.ValidTotalCoverageRate = 0
		} else {
			summary.ValidTotalCoverageRate = float64(summary.Run1Succeeded) / float64(summary.Run1Attempted)
		}
	}
	if totalDimSum > 0 {
		summary.ScoredDimensionCoverageRate = float64(scoredDimSum) / float64(totalDimSum)
	}
	if summary.Reliability.AllRunsAttempted > 0 {
		n := float64(summary.Reliability.AllRunsAttempted)
		summary.Reliability.FirstTryFormatFailRate = float64(summary.Reliability.FirstTryFormatFailures) / n
		summary.Reliability.FinalFormatFailRate = float64(summary.Reliability.FinalFormatFailures) / n
		summary.Reliability.TotalFailureRate = float64(summary.Reliability.AllRunsAttempted-summary.Reliability.AllRunsSucceeded) / n
		summary.Reliability.MeanModelCalls = float64(totalModelCalls) / n
	}

	summary.Latency = LatencySummary{
		Sandbox:  computeLatencyStats(sandboxMS),
		Stage1:   computeLatencyStats(stage1MS),
		Stage2:   computeLatencyStats(stage2MS),
		LLM:      computeLatencyStats(llmMS),
		EndToEnd: computeLatencyStats(e2eMS),
	}

	if arm == "B0" {
		summary.PairedCount = len(b0FuncPairs)
		if len(b0FuncPairs) > 0 {
			m := summarizeDimensionFromPairs("functionality", "功能正确性", b0FuncPairs, b0FuncRawAI, b0FuncRawExp)
			summary.FunctionalityMetrics = &m
			summary.DimensionMetrics = []DimensionAggregateMetrics{m}
		}
		return summary, nil
	}

	// Reuse domain.BuildComparisonWithProviders per assignment, then aggregate all pairs
	// using domain.SummarizeComparisonPairs.
	var allPairs []domain.ComparisonPair
	provider := armProvider(arm)
	for _, assignID := range ds.Order {
		subs := subsByAssign[assignID]
		if len(subs) == 0 {
			continue
		}
		comp := domain.BuildComparisonWithProviders(assignID, subs, ratings, []string{provider})
		allPairs = append(allPairs, comp.Pairs...)
	}
	summary.PairedCount = len(allPairs)
	summary.TotalMetrics = domain.SummarizeComparisonPairs(allPairs)
	if len(allPairs) > 0 {
		summary.DimensionMetrics = aggregateDimensions(allPairs)
		for i := range summary.DimensionMetrics {
			if summary.DimensionMetrics[i].CanonicalKey == "functionality" {
				cp := summary.DimensionMetrics[i]
				summary.FunctionalityMetrics = &cp
				break
			}
		}
	}

	// Repeatability metrics (samples with >= 2 successful runs).
	repSummary, repRows := computeRepeatability(ds, sampleSet, repeatBuckets, arm)
	summary.Repeatability = repSummary
	return summary, repRows
}

func buildB0FunctionalityPair(assign BenchmarkAssignment, sampleID string, ev *domain.Evaluation, ratings []domain.ExpertRating) (domain.ComparisonPair, float64, float64, bool) {
	if ev == nil || len(ratings) == 0 {
		return domain.ComparisonPair{}, 0, 0, false
	}
	var funcDim *domain.DimensionScore
	for i := range ev.Dimensions {
		if i < len(assign.Rubric) && isFunctionalityRubric(assign.Rubric[i]) && !ev.Dimensions[i].Unscored && ev.Dimensions[i].MaxScore > 0 {
			funcDim = &ev.Dimensions[i]
			break
		}
	}
	if funcDim == nil {
		return domain.ComparisonPair{}, 0, 0, false
	}
	// Deduplicate latest rating per expert, matching comparison.go semantics.
	latest := latestExpertsMap(ratings)
	expSum, expCount := 0.0, 0
	for _, r := range latest {
		for _, d := range r.Dimensions {
			if d.Key == funcDim.Key && d.MaxScore == funcDim.MaxScore {
				expSum += float64(d.Score)
				expCount++
				break
			}
		}
	}
	if expCount == 0 {
		return domain.ComparisonPair{}, 0, 0, false
	}
	expRaw := expSum / float64(expCount)
	aiRaw := float64(funcDim.Score)
	aiNorm := aiRaw / float64(funcDim.MaxScore) * 100
	expNorm := expRaw / float64(funcDim.MaxScore) * 100
	pair := domain.ComparisonPair{
		SubmissionID: sampleID,
		StudentID:    sampleID,
		AITotal:      aiNorm,
		ExpertMean:   expNorm,
		Difference:   aiNorm - expNorm,
		ExpertCount:  expCount,
	}
	return pair, aiRaw, expRaw, true
}

func summarizeDimensionFromPairs(canonicalKey, displayName string, pairs []domain.ComparisonPair, rawAI, rawExp []float64) DimensionAggregateMetrics {
	normMetrics := domain.SummarizeComparisonPairs(pairs)
	out := DimensionAggregateMetrics{
		CanonicalKey:       canonicalKey,
		DisplayName:        displayName,
		PairedCount:        len(pairs),
		NormAIMean:         normMetrics.AIMean,
		NormAIStdDev:       normMetrics.AIStdDev,
		NormExpertMean:     normMetrics.ExpertMean,
		NormExpertStdDev:   normMetrics.ExpertStdDev,
		NormMAE:            normMetrics.MeanAbsoluteError,
		NormRMSE:           normMetrics.RootMeanSquaredError,
		NormBias:           normMetrics.MeanBias,
		WithinFiveNormRate: normMetrics.WithinFivePointsRate,
	}
	n := float64(len(rawAI))
	if n > 0 {
		var aiS, expS, mae, mse, bias float64
		for i := range rawAI {
			aiS += rawAI[i]
			expS += rawExp[i]
			d := rawAI[i] - rawExp[i]
			mae += math.Abs(d)
			mse += d * d
			bias += d
		}
		out.RawAIMean = aiS / n
		out.RawExpertMean = expS / n
		out.RawMAE = mae / n
		out.RawRMSE = math.Sqrt(mse / n)
		out.RawBias = bias / n
	}
	return out
}

func aggregateDimensions(pairs []domain.ComparisonPair) []DimensionAggregateMetrics {
	order := []struct {
		key  string
		name string
	}{
		{"functionality", "功能正确性"},
		{"robustness", "鲁棒性"},
		{"maintainability", "代码质量/可维护性"},
		{"efficiency", "算法效率"},
	}
	type bucket struct {
		pairs  []domain.ComparisonPair
		rawAI  []float64
		rawExp []float64
	}
	buckets := map[string]*bucket{}
	for _, p := range pairs {
		for _, d := range p.Dimensions {
			if d.MaxScore <= 0 {
				continue
			}
			alias := canonicalDimAlias(domain.RubricItem{Key: d.Key, Name: d.Name})
			if alias == "" {
				alias = d.Key
			}
			b, ok := buckets[alias]
			if !ok {
				b = &bucket{}
				buckets[alias] = b
			}
			aiNorm := float64(d.AIScore) / float64(d.MaxScore) * 100
			expNorm := d.ExpertMean / float64(d.MaxScore) * 100
			b.pairs = append(b.pairs, domain.ComparisonPair{
				SubmissionID: p.SubmissionID,
				StudentID:    p.StudentID,
				AITotal:      aiNorm,
				ExpertMean:   expNorm,
				Difference:   aiNorm - expNorm,
				ExpertCount:  p.ExpertCount,
			})
			b.rawAI = append(b.rawAI, float64(d.AIScore))
			b.rawExp = append(b.rawExp, d.ExpertMean)
		}
	}
	var out []DimensionAggregateMetrics
	seen := map[string]bool{}
	for _, item := range order {
		if b, ok := buckets[item.key]; ok && len(b.pairs) > 0 {
			out = append(out, summarizeDimensionFromPairs(item.key, item.name, b.pairs, b.rawAI, b.rawExp))
			seen[item.key] = true
		}
	}
	for k, b := range buckets {
		if !seen[k] && len(b.pairs) > 0 {
			out = append(out, summarizeDimensionFromPairs(k, k, b.pairs, b.rawAI, b.rawExp))
		}
	}
	return out
}

func computeRepeatability(ds *Dataset, sampleSet map[string]SampleSpec, buckets map[string][]RunRecord, arm string) (*RepeatabilitySummary, []RepeatabilitySampleRow) {
	var rows []RepeatabilitySampleRow
	var sumPopSD, sumSampleSD, maxSampleSD, sumRange, maxRange float64
	zeroCount, maxRuns := 0, 0

	sampleIDs := make([]string, 0, len(buckets))
	for id := range buckets {
		sampleIDs = append(sampleIDs, id)
	}
	sort.Strings(sampleIDs)

	for _, id := range sampleIDs {
		recs := buckets[id]
		if len(recs) < 2 {
			continue
		}
		sort.Slice(recs, func(i, j int) bool { return recs[i].RunIndex < recs[j].RunIndex })
		scores := make([]float64, 0, len(recs))
		minV, maxV, sum := math.Inf(1), math.Inf(-1), 0.0
		for _, r := range recs {
			sc := float64(r.Evaluation.Total) / float64(r.Evaluation.MaxTotal) * 100
			scores = append(scores, sc)
			sum += sc
			if sc < minV {
				minV = sc
			}
			if sc > maxV {
				maxV = sc
			}
		}
		mean := sum / float64(len(scores))
		var sq float64
		for _, sc := range scores {
			d := sc - mean
			sq += d * d
		}
		popSD := math.Sqrt(sq / float64(len(scores)))
		sampleSD := math.Sqrt(sq / float64(len(scores)-1))
		rng := maxV - minV
		if rng <= 1e-9 {
			zeroCount++
		}
		sumPopSD += popSD
		sumSampleSD += sampleSD
		if sampleSD > maxSampleSD {
			maxSampleSD = sampleSD
		}
		sumRange += rng
		if rng > maxRange {
			maxRange = rng
		}
		if len(scores) > maxRuns {
			maxRuns = len(scores)
		}
		s := sampleSet[id]
		rows = append(rows, RepeatabilitySampleRow{
			SampleID:     id,
			AssignmentID: s.AssignmentID,
			Language:     s.Language,
			Arm:          arm,
			Scores:       scores,
			Mean:         mean,
			PopSD:        popSD,
			SampleSD:     sampleSD,
			Range:        rng,
		})
	}
	if len(rows) == 0 {
		return nil, nil
	}
	n := float64(len(rows))
	return &RepeatabilitySummary{
		SampleCount:      len(rows),
		RunsPerSample:    maxRuns,
		MeanPopSD:        sumPopSD / n,
		MeanSampleSD:     sumSampleSD / n,
		MaxSampleSD:      maxSampleSD,
		MeanRange:        sumRange / n,
		MaxRange:         maxRange,
		ZeroVarianceRate: float64(zeroCount) / n,
	}, rows
}

func computeLatencyStats(valuesMS []float64) LatencyStats {
	if len(valuesMS) == 0 {
		return LatencyStats{}
	}
	cp := append([]float64(nil), valuesMS...)
	sort.Float64s(cp)
	sum := 0.0
	for _, v := range cp {
		sum += v
	}
	return LatencyStats{
		Count: len(cp),
		MeanS: (sum / float64(len(cp))) / 1000.0,
		P50S:  percentileLinear(cp, 0.50) / 1000.0,
		P95S:  percentileLinear(cp, 0.95) / 1000.0,
	}
}

// percentileLinear computes R-7 linear-interpolated percentile on a sorted slice.
func percentileLinear(sorted []float64, p float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	if len(sorted) == 1 || p <= 0 {
		return sorted[0]
	}
	if p >= 1 {
		return sorted[len(sorted)-1]
	}
	pos := p * float64(len(sorted)-1)
	lo := int(math.Floor(pos))
	hi := int(math.Ceil(pos))
	if lo == hi {
		return sorted[lo]
	}
	frac := pos - float64(lo)
	return sorted[lo]*(1-frac) + sorted[hi]*frac
}

func latestExpertsMap(ratings []domain.ExpertRating) map[string]domain.ExpertRating {
	out := map[string]domain.ExpertRating{}
	for _, r := range ratings {
		name := strings.ToLower(strings.Join(strings.Fields(r.ExpertName), " "))
		if name == "" {
			continue
		}
		prev, ok := out[name]
		if !ok || r.CreatedAt.After(prev.CreatedAt) || (r.CreatedAt.Equal(prev.CreatedAt) && r.ID > prev.ID) {
			out[name] = r
		}
	}
	return out
}

func computeInterRater(samples []SampleSpec, ratings map[string][]domain.ExpertRating) *InterRaterSummary {
	var diffs []float64
	within5 := 0
	for _, s := range samples {
		latest := latestExpertsMap(ratings[s.SampleID])
		if len(latest) < 2 {
			continue
		}
		names := make([]string, 0, len(latest))
		for k := range latest {
			names = append(names, k)
		}
		sort.Strings(names)
		a := latest[names[0]]
		b := latest[names[1]]
		if a.MaxTotal <= 0 || b.MaxTotal <= 0 {
			continue
		}
		ta := float64(a.Total) / float64(a.MaxTotal) * 100
		tb := float64(b.Total) / float64(b.MaxTotal) * 100
		d := math.Abs(ta - tb)
		diffs = append(diffs, d)
		if d <= 5+1e-9 {
			within5++
		}
	}
	if len(diffs) == 0 {
		return nil
	}
	var mae, mse float64
	for _, d := range diffs {
		mae += d
		mse += d * d
	}
	n := float64(len(diffs))
	return &InterRaterSummary{
		PairedSamples:        len(diffs),
		MAE:                  mae / n,
		RMSE:                 math.Sqrt(mse / n),
		MeanAbsDiff:          mae / n,
		WithinFivePointsRate: float64(within5) / n,
	}
}

func buildPerSampleRows(ds *Dataset, samples []SampleSpec, runs map[RunKey]RunRecord, ratings map[string][]domain.ExpertRating) []PerSampleComparisonRow {
	rows := make([]PerSampleComparisonRow, 0, len(samples))
	for _, s := range samples {
		assign := ds.Assignments[s.AssignmentID]
		row := PerSampleComparisonRow{
			SampleID:     s.SampleID,
			AssignmentID: s.AssignmentID,
			Language:     s.Language,
			B1Status:     "not_run",
			B2Status:     "not_run",
		}
		latestExp := latestExpertsMap(ratings[s.SampleID])
		if len(latestExp) > 0 {
			totSum, funcSum, funcCnt := 0.0, 0.0, 0
			for _, r := range latestExp {
				if r.MaxTotal > 0 {
					totSum += float64(r.Total) / float64(r.MaxTotal) * 100
				}
				for _, d := range r.Dimensions {
					if canonicalDimAlias(domain.RubricItem{Key: d.Key, Name: d.Name}) == "functionality" {
						funcSum += float64(d.Score)
						funcCnt++
						break
					}
				}
			}
			expTot := totSum / float64(len(latestExp))
			row.ExpertTotal = &expTot
			if funcCnt > 0 {
				ef := funcSum / float64(funcCnt)
				row.ExpertFunc = &ef
			}
		}

		if r0, ok := runs[RunKey{SampleID: s.SampleID, Arm: "B0", RunIndex: 1}]; ok && r0.Success && r0.Evaluation != nil {
			if r0.Evaluation.Execution != nil {
				row.SandboxPassed = formatPassed(r0.Evaluation.Execution)
			}
			for i, d := range r0.Evaluation.Dimensions {
				if i < len(assign.Rubric) && isFunctionalityRubric(assign.Rubric[i]) && !d.Unscored {
					sc := d.Score
					row.B0Func = &sc
					if row.ExpertFunc != nil {
						diff := float64(sc) - *row.ExpertFunc
						row.B0FuncDiff = &diff
					}
					break
				}
			}
		}
		if r1, ok := runs[RunKey{SampleID: s.SampleID, Arm: "B1", RunIndex: 1}]; ok {
			if r1.Success && r1.Evaluation != nil {
				row.B1Status = "ok"
				if row.SandboxPassed == "" && r1.Evaluation.Execution != nil {
					row.SandboxPassed = formatPassed(r1.Evaluation.Execution)
				}
				tot := float64(r1.Evaluation.Total) / float64(r1.Evaluation.MaxTotal) * 100
				row.B1Total = &tot
				if row.ExpertTotal != nil {
					diff := tot - *row.ExpertTotal
					row.B1Diff = &diff
				}
			} else {
				row.B1Status = r1.ErrorKind
			}
		}
		if r2, ok := runs[RunKey{SampleID: s.SampleID, Arm: "B2", RunIndex: 1}]; ok {
			if r2.Success && r2.Evaluation != nil {
				row.B2Status = "ok"
				if row.SandboxPassed == "" && r2.Evaluation.Execution != nil {
					row.SandboxPassed = formatPassed(r2.Evaluation.Execution)
				}
				tot := float64(r2.Evaluation.Total) / float64(r2.Evaluation.MaxTotal) * 100
				row.B2Total = &tot
				if row.ExpertTotal != nil {
					diff := tot - *row.ExpertTotal
					row.B2Diff = &diff
				}
			} else {
				row.B2Status = r2.ErrorKind
			}
		}
		rows = append(rows, row)
	}
	return rows
}

func formatPassed(exec *domain.ExecutionEvidence) string {
	if exec == nil {
		return ""
	}
	if !exec.CompileOK {
		return "CE"
	}
	return strings.TrimSpace(strings.Join([]string{itoa(exec.Passed), "/", itoa(exec.Total)}, ""))
}

func itoa(v int) string {
	if v == 0 {
		return "0"
	}
	neg := v < 0
	if neg {
		v = -v
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
