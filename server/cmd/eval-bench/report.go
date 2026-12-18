package main

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

func writeBenchmarkOutputs(outDir string, ds *Dataset, report *BenchmarkReport, arms []string) error {
	if err := os.MkdirAll(outDir, 0755); err != nil {
		return err
	}
	// 1. summary.json
	jsonBytes, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(outDir, "summary.json"), append(jsonBytes, '\n'), 0644); err != nil {
		return err
	}

	// 2. summary.md
	md := renderMarkdownSummary(ds, report, arms)
	if err := os.WriteFile(filepath.Join(outDir, "summary.md"), []byte(md), 0644); err != nil {
		return err
	}

	// 3. per_sample_comparison.csv
	if err := writePerSampleCSV(filepath.Join(outDir, "per_sample_comparison.csv"), report.PerSampleRows); err != nil {
		return err
	}

	// 4. repeatability_detail.csv
	if err := writeRepeatabilityCSV(filepath.Join(outDir, "repeatability_detail.csv"), report.RepeatabilityDetail); err != nil {
		return err
	}
	return nil
}

func renderMarkdownSummary(ds *Dataset, report *BenchmarkReport, arms []string) string {
	var b bytes.Buffer
	fmt.Fprintf(&b, "# B0 / B1 / B2 对照实验与重复性评测汇总报告\n\n")
	fmt.Fprintf(&b, "- **生成时间**：%s\n", report.GeneratedAt.Format("2006-01-02 15:04:05 UTC"))
	if report.ExperimentName != "" {
		fmt.Fprintf(&b, "- **实验名称**：`%s`\n", report.ExperimentName)
	}
	if report.DataFile != "" {
		fmt.Fprintf(&b, "- **数据文件**：`%s`\n", report.DataFile)
	} else {
		if report.AssignmentsFile != "" {
			fmt.Fprintf(&b, "- **题目文件**：`%s`\n", report.AssignmentsFile)
		}
		if report.SamplesFile != "" {
			fmt.Fprintf(&b, "- **样本文件**：`%s`\n", report.SamplesFile)
		}
		if report.AssignmentsFile == "" && report.SamplesFile == "" && report.DatasetDir != "" {
			fmt.Fprintf(&b, "- **数据集目录**：`%s`\n", report.DatasetDir)
		}
	}
	if report.RatingsFile != "" {
		fmt.Fprintf(&b, "- **人工基准文件**：`%s`\n", report.RatingsFile)
	}
	fmt.Fprintf(&b, "- **样本总数**：%d（含人工基准：%d，重复性抽样：%d，B1∩B2 共同有效配对：%d）\n\n",
		report.SampleCount, report.RatedSampleCount, report.RepeatSampleCount, report.CommonValidCount)

	// Table 1: Overall accuracy & reliability
	fmt.Fprintf(&b, "## 1. 总分准确性与格式可靠性汇总（复用 comparison.go 统计口径）\n\n")
	writeArmAccuracyTable(&b, report.Arms, arms)

	if len(report.CommonValidArms) > 0 {
		fmt.Fprintf(&b, "\n### 1.1 B1 ∩ B2 共同有效样本集对比（N = %d）\n\n", report.CommonValidCount)
		commonOrder := []string{}
		for _, arm := range arms {
			if _, ok := report.CommonValidArms[arm]; ok {
				commonOrder = append(commonOrder, arm)
			}
		}
		writeArmAccuracyTable(&b, report.CommonValidArms, commonOrder)
	}

	// Table 2: Per-dimension comparison (including B0 functionality)
	fmt.Fprintf(&b, "\n## 2. 分维度误差对比（原始分值 & 百分制归一化）\n\n")
	fmt.Fprintf(&b, "| 实验组 | 维度 | 配对样本数 | AI 均值(原始) | 人工均值(原始) | 原始 MAE | 原始 RMSE | 归一化 MAE(百分制) | 归一化 RMSE(百分制) | 归一化偏差 | 归一化 5 分内一致率 |\n")
	fmt.Fprintf(&b, "| --- | --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |\n")
	for _, arm := range arms {
		s := report.Arms[arm]
		if s == nil {
			continue
		}
		for _, dm := range s.DimensionMetrics {
			fmt.Fprintf(&b, "| %s | %s | %d | %.2f | %.2f | %.2f | %.2f | %.2f | %.2f | %+.2f | %.1f%% |\n",
				armLabel(arm), dm.DisplayName, dm.PairedCount,
				dm.RawAIMean, dm.RawExpertMean, dm.RawMAE, dm.RawRMSE,
				dm.NormMAE, dm.NormRMSE, dm.NormBias, dm.WithinFiveNormRate*100)
		}
	}

	// Table 3: Repeatability
	fmt.Fprintf(&b, "\n## 3. 3 次重复性评测汇总（稳定性）\n\n")
	fmt.Fprintf(&b, "| 实验组 | 抽样样本数 | 每样本次数 | 单样本标准差均值 (Sample SD) | 单样本总体 SD 均值 (Pop SD) | 最大单样本 SD | 平均极差 (Max-Min) | 最大极差 | 零波动比例 |\n")
	fmt.Fprintf(&b, "| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |\n")
	hasRep := false
	for _, arm := range arms {
		s := report.Arms[arm]
		if s == nil || s.Repeatability == nil {
			continue
		}
		hasRep = true
		r := s.Repeatability
		fmt.Fprintf(&b, "| %s | %d | %d | %.3f | %.3f | %.3f | %.2f | %.2f | %.1f%% |\n",
			armLabel(arm), r.SampleCount, r.RunsPerSample,
			r.MeanSampleSD, r.MeanPopSD, r.MaxSampleSD, r.MeanRange, r.MaxRange, r.ZeroVarianceRate*100)
	}
	if !hasRep {
		fmt.Fprintf(&b, "| - | 0 | - | - | - | - | - | - | - |\n")
	}

	// Table 4: Latency & Model Calls
	fmt.Fprintf(&b, "\n## 4. 处理耗时（P50 / P95 / 均值）与调用开销\n\n")
	fmt.Fprintf(&b, "| 实验组 | 成功运行次 | 平均模型调用次 | 沙箱耗时 P50/P95 (s) | 阶段一 P50/P95 (s) | 阶段二 P50/P95 (s) | 模型总耗时 P50/P95 (s) | 端到端 P50/P95/均值 (s) |\n")
	fmt.Fprintf(&b, "| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |\n")
	for _, arm := range arms {
		s := report.Arms[arm]
		if s == nil {
			continue
		}
		l := s.Latency
		s1Str := "-"
		if arm == "B2" && l.Stage1.Count > 0 {
			s1Str = fmt.Sprintf("%.2f / %.2f", l.Stage1.P50S, l.Stage1.P95S)
		}
		s2Str := "-"
		llmStr := "-"
		if arm != "B0" && l.LLM.Count > 0 {
			s2Str = fmt.Sprintf("%.2f / %.2f", l.Stage2.P50S, l.Stage2.P95S)
			llmStr = fmt.Sprintf("%.2f / %.2f", l.LLM.P50S, l.LLM.P95S)
		}
		fmt.Fprintf(&b, "| %s | %d | %.2f | %.2f / %.2f | %s | %s | %s | %.2f / %.2f / %.2f |\n",
			armLabel(arm), s.Reliability.AllRunsSucceeded, s.Reliability.MeanModelCalls,
			l.Sandbox.P50S, l.Sandbox.P95S, s1Str, s2Str, llmStr,
			l.EndToEnd.P50S, l.EndToEnd.P95S, l.EndToEnd.MeanS)
	}

	// Table 5: Per-Assignment & Per-Language breakdown
	if len(report.ByAssignment) > 0 {
		fmt.Fprintf(&b, "\n## 5. 按题目分组总分误差汇总\n\n")
		fmt.Fprintf(&b, "| 题目 | 语言 | 实验组 | 配对数 | AI 均值±SD | 人工均值±SD | MAE | RMSE | 5 分内一致率 |\n")
		fmt.Fprintf(&b, "| --- | --- | --- | ---: | ---: | ---: | ---: | ---: | ---: |\n")
		for _, assignID := range ds.Order {
			assign := ds.Assignments[assignID]
			group := report.ByAssignment[assignID]
			for _, arm := range arms {
				s := group[arm]
				if s == nil {
					continue
				}
				if s.TotalMetrics == nil {
					fmt.Fprintf(&b, "| %s %s | %s | %s | %d | N/A | N/A | N/A | N/A | N/A |\n",
						assignID, assign.Title, assign.Language, armLabel(arm), s.PairedCount)
					continue
				}
				m := s.TotalMetrics
				fmt.Fprintf(&b, "| %s %s | %s | %s | %d | %.2f±%.2f | %.2f±%.2f | %.2f | %.2f | %.1f%% |\n",
					assignID, assign.Title, assign.Language, armLabel(arm), s.PairedCount,
					m.AIMean, m.AIStdDev, m.ExpertMean, m.ExpertStdDev, m.MeanAbsoluteError, m.RootMeanSquaredError, m.WithinFivePointsRate*100)
			}
		}
	}

	if len(report.ByLanguage) > 1 {
		fmt.Fprintf(&b, "\n## 6. 按编程语言分组汇总\n\n")
		fmt.Fprintf(&b, "| 语言 | 实验组 | 配对数 | AI 均值±SD | 人工均值±SD | MAE | RMSE | 5 分内一致率 |\n")
		fmt.Fprintf(&b, "| --- | --- | ---: | ---: | ---: | ---: | ---: | ---: |\n")
		langs := make([]string, 0, len(report.ByLanguage))
		for k := range report.ByLanguage {
			langs = append(langs, k)
		}
		sort.Strings(langs)
		for _, lang := range langs {
			for _, arm := range arms {
				s := report.ByLanguage[lang][arm]
				if s == nil || s.TotalMetrics == nil {
					continue
				}
				m := s.TotalMetrics
				fmt.Fprintf(&b, "| %s | %s | %d | %.2f±%.2f | %.2f±%.2f | %.2f | %.2f | %.1f%% |\n",
					lang, armLabel(arm), s.PairedCount,
					m.AIMean, m.AIStdDev, m.ExpertMean, m.ExpertStdDev, m.MeanAbsoluteError, m.RootMeanSquaredError, m.WithinFivePointsRate*100)
			}
		}
	}

	if report.InterRater != nil {
		ir := report.InterRater
		fmt.Fprintf(&b, "\n## 附：人工评分者间初始一致性\n\n")
		fmt.Fprintf(&b, "- 双评配对样本数：%d\n- 评分者间 MAE：%.2f\n- 评分者间 RMSE：%.2f\n- 5 分内一致率：%.1f%%\n",
			ir.PairedSamples, ir.MAE, ir.RMSE, ir.WithinFivePointsRate*100)
	}

	fmt.Fprintf(&b, "\n> 注：B0（纯沙箱测试）严格遵循不将未评分非功能维度补零的原则，总分误差记为 `N/A`，仅在表 2 参与功能正确性维度对比与可评分维度覆盖率对比。\n")
	return b.String()
}

func writeArmAccuracyTable(b *bytes.Buffer, armMap map[string]*ArmSummary, arms []string) {
	fmt.Fprintf(b, "| 实验组 | 配对数 | 总分有效覆盖率 | 维度可评覆盖率 | AI 均值±SD | 人工均值±SD | 平均偏差 | MAE | RMSE | 5 分内一致率 | 首次格式重试率 | 最终格式失败率 |\n")
	fmt.Fprintf(b, "| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |\n")
	for _, arm := range arms {
		s := armMap[arm]
		if s == nil {
			continue
		}
		if s.TotalMetrics == nil {
			fmt.Fprintf(b, "| %s | %d(仅功能) | %.1f%% | %.1f%% | N/A | N/A | N/A | N/A | N/A | N/A | %.1f%% | %.1f%% |\n",
				armLabel(arm), s.PairedCount,
				s.ValidTotalCoverageRate*100, s.ScoredDimensionCoverageRate*100,
				s.Reliability.FirstTryFormatFailRate*100, s.Reliability.FinalFormatFailRate*100)
			continue
		}
		m := s.TotalMetrics
		fmt.Fprintf(b, "| %s | %d | %.1f%% | %.1f%% | %.2f±%.2f | %.2f±%.2f | %+.2f | %.2f | %.2f | %.1f%% | %.1f%% | %.1f%% |\n",
			armLabel(arm), s.PairedCount,
			s.ValidTotalCoverageRate*100, s.ScoredDimensionCoverageRate*100,
			m.AIMean, m.AIStdDev, m.ExpertMean, m.ExpertStdDev,
			m.MeanBias, m.MeanAbsoluteError, m.RootMeanSquaredError, m.WithinFivePointsRate*100,
			s.Reliability.FirstTryFormatFailRate*100, s.Reliability.FinalFormatFailRate*100)
	}
}

func armLabel(arm string) string {
	switch arm {
	case "B0":
		return "B0 (纯沙箱)"
	case "B1":
		return "B1 (单阶段直评)"
	case "B2":
		return "B2 (两阶段评估)"
	default:
		return arm
	}
}

func writePerSampleCSV(path string, rows []PerSampleComparisonRow) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	w := csv.NewWriter(f)
	_ = w.Write([]string{
		"sample_id", "assignment_id", "language", "sandbox_passed",
		"expert_total", "expert_func",
		"b0_func", "b0_func_diff",
		"b1_status", "b1_total", "b1_diff",
		"b2_status", "b2_total", "b2_diff",
	})
	for _, r := range rows {
		_ = w.Write([]string{
			r.SampleID, r.AssignmentID, r.Language, r.SandboxPassed,
			fmtFloatPtr(r.ExpertTotal), fmtFloatPtr(r.ExpertFunc),
			fmtIntPtr(r.B0Func), fmtFloatPtr(r.B0FuncDiff),
			r.B1Status, fmtFloatPtr(r.B1Total), fmtFloatPtr(r.B1Diff),
			r.B2Status, fmtFloatPtr(r.B2Total), fmtFloatPtr(r.B2Diff),
		})
	}
	w.Flush()
	return f.Close()
}

func writeRepeatabilityCSV(path string, rows []RepeatabilitySampleRow) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	w := csv.NewWriter(f)
	_ = w.Write([]string{"arm", "sample_id", "assignment_id", "language", "scores", "mean", "sample_sd", "pop_sd", "range"})
	for _, r := range rows {
		parts := make([]string, len(r.Scores))
		for i, sc := range r.Scores {
			parts[i] = fmt.Sprintf("%.2f", sc)
		}
		_ = w.Write([]string{
			r.Arm, r.SampleID, r.AssignmentID, r.Language,
			strings.Join(parts, ";"),
			fmt.Sprintf("%.2f", r.Mean),
			fmt.Sprintf("%.4f", r.SampleSD),
			fmt.Sprintf("%.4f", r.PopSD),
			fmt.Sprintf("%.2f", r.Range),
		})
	}
	w.Flush()
	return f.Close()
}

type BlindFeedbackKey struct {
	SampleID  string `json:"sampleId"`
	FeedbackA string `json:"feedbackA"`
	FeedbackB string `json:"feedbackB"`
}

func exportBlindFeedback(outDir string, ds *Dataset, runs map[RunKey]RunRecord, seed int64) error {
	if err := os.MkdirAll(outDir, 0755); err != nil {
		return err
	}
	rng := rand.New(rand.NewSource(seed))
	f, err := os.Create(filepath.Join(outDir, "blind_feedback.csv"))
	if err != nil {
		return err
	}
	w := csv.NewWriter(f)
	_ = w.Write([]string{
		"sample_id", "assignment_id", "assignment_title", "code_file",
		"feedback_a_summary", "feedback_a_issues", "feedback_a_improvements",
		"feedback_b_summary", "feedback_b_issues", "feedback_b_improvements",
		"a_factuality_1_5", "a_location_1_5", "a_actionability_1_5", "a_clarity_1_5",
		"b_factuality_1_5", "b_location_1_5", "b_actionability_1_5", "b_clarity_1_5",
		"hallucination_notes",
	})
	var keys []BlindFeedbackKey
	for _, s := range ds.Samples {
		r1, ok1 := runs[RunKey{SampleID: s.SampleID, Arm: "B1", RunIndex: 1}]
		r2, ok2 := runs[RunKey{SampleID: s.SampleID, Arm: "B2", RunIndex: 1}]
		if !ok1 || !ok2 || !r1.Success || !r2.Success || r1.Evaluation == nil || r2.Evaluation == nil {
			continue
		}
		evA, evB := r1.Evaluation, r2.Evaluation
		key := BlindFeedbackKey{SampleID: s.SampleID, FeedbackA: "B1", FeedbackB: "B2"}
		if rng.Intn(2) == 1 {
			evA, evB = r2.Evaluation, r1.Evaluation
			key.FeedbackA, key.FeedbackB = "B2", "B1"
		}
		keys = append(keys, key)
		assign := ds.Assignments[s.AssignmentID]
		_ = w.Write([]string{
			s.SampleID, s.AssignmentID, assign.Title, s.CodeFile,
			evA.Summary, strings.Join(evA.Issues, " | "), strings.Join(evA.Improvements, " | "),
			evB.Summary, strings.Join(evB.Issues, " | "), strings.Join(evB.Improvements, " | "),
			"", "", "", "", "", "", "", "", "",
		})
	}
	w.Flush()
	if err := f.Close(); err != nil {
		return err
	}
	keyBytes, err := json.MarshalIndent(keys, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(outDir, "blind_key.json"), append(keyBytes, '\n'), 0600); err != nil {
		return err
	}
	fmt.Printf("Exported %d paired blind-feedback items to %s\n", len(keys), outDir)
	return nil
}

func fmtFloatPtr(v *float64) string {
	if v == nil {
		return ""
	}
	return fmt.Sprintf("%.2f", *v)
}

func fmtIntPtr(v *int) string {
	if v == nil {
		return ""
	}
	return strconv.Itoa(*v)
}
