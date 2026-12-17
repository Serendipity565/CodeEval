package evaluator

import (
	"fmt"
	"strings"
	"testing"

	"codeeval/server/internal/domain"
)

func TestShouldTriggerReflection(t *testing.T) {
	baseEval := &domain.Evaluation{
		Total: 80,
		Dimensions: []domain.DimensionScore{
			{Key: "correctness", Score: 45, MaxScore: 45},
			{Key: "robustness", Score: 15, MaxScore: 20},
			{Key: "quality", Score: 10, MaxScore: 20},
			{Key: "efficiency", Score: 10, MaxScore: 15},
		},
	}

	// No difference at all -> do not trigger.
	sameReview := &domain.Review{
		Total:   80,
		Comment: "确认原评分",
		Dimensions: []domain.HumanScore{
			{Key: "correctness", Score: 45, MaxScore: 45},
			{Key: "robustness", Score: 15, MaxScore: 20},
			{Key: "quality", Score: 10, MaxScore: 20},
			{Key: "efficiency", Score: 10, MaxScore: 15},
		},
	}
	if ok, delta := ShouldTriggerReflection(baseEval, sameReview); ok || delta != 0 {
		t.Fatalf("expected no trigger for identical scores, got ok=%v delta=%d", ok, delta)
	}

	// Single dimension delta >= 3 -> trigger.
	dimDeltaReview := &domain.Review{
		Total: 84,
		Dimensions: []domain.HumanScore{
			{Key: "correctness", Score: 45, MaxScore: 45},
			{Key: "robustness", Score: 15, MaxScore: 20},
			{Key: "quality", Score: 14, MaxScore: 20},
			{Key: "efficiency", Score: 10, MaxScore: 15},
		},
	}
	if ok, delta := ShouldTriggerReflection(baseEval, dimDeltaReview); !ok || delta != 4 {
		t.Fatalf("expected trigger with delta=4, got ok=%v delta=%d", ok, delta)
	}

	// Small delta (1 point) + explicit teacher rationale -> trigger.
	commentedReview := &domain.Review{
		Total:   81,
		Comment: "入门阶段循环变量 i/j 不扣分",
		Dimensions: []domain.HumanScore{
			{Key: "correctness", Score: 45, MaxScore: 45},
			{Key: "robustness", Score: 15, MaxScore: 20},
			{Key: "quality", Score: 11, MaxScore: 20},
			{Key: "efficiency", Score: 10, MaxScore: 15},
		},
	}
	if ok, delta := ShouldTriggerReflection(baseEval, commentedReview); !ok || delta != 1 {
		t.Fatalf("expected trigger for commented correction, got ok=%v delta=%d", ok, delta)
	}
}

func TestApplyCalibrationPatchOperatorsAndCaps(t *testing.T) {
	// v1: initial add of rule, focus item, and exemplar.
	patch1 := domain.CalibrationPatch{
		ShouldEvolve: true,
		Summary:      "循环变量命名不扣分，并增加整数溢出检查项",
		AddRules: []domain.CalibrationRule{
			{
				DimensionKey:    "quality",
				TriggerPattern:  "循环索引使用 i/j",
				CalibrationRule: "不因单字母循环变量扣分",
				BiasType:        "over_penalized",
			},
			{
				DimensionKey:    "efficiency",
				TriggerPattern:  "双重循环暴力求解",
				CalibrationRule: "效率维度上限 8 分",
				BiasType:        "under_penalized",
			},
		},
		AddFocusItems: []domain.AnalysisFocusItem{
			{Category: "robustness", CheckItem: "检查 n<=1e5 场景下的 32 位整型溢出"},
		},
		AddExemplar: &domain.CalibrationExemplar{
			CodeSummary:      "哈希表一次遍历，循环变量为 i",
			ExecutionSummary: "6/6 测试通过",
			Scores:           []domain.HumanScore{{Key: "quality", Name: "代码质量", Score: 19, MaxScore: 20}},
			Rationale:        "命名简洁清晰，不因单字母循环变量扣分",
		},
	}
	v1 := ApplyCalibrationPatch(nil, patch1, "10", "101", "201", 4)
	if v1.Version != 1 || v1.Status != domain.CalibrationStatusCandidate {
		t.Fatalf("unexpected v1 metadata: version=%d status=%s", v1.Version, v1.Status)
	}
	if len(v1.ActiveRules()) != 2 || len(v1.ActiveFocusItems()) != 1 || len(v1.ActiveExemplars()) != 1 {
		t.Fatalf("unexpected v1 active counts: rules=%d focus=%d exemplars=%d",
			len(v1.ActiveRules()), len(v1.ActiveFocusItems()), len(v1.ActiveExemplars()))
	}

	// v2: refine rule-1 (supportCount -> 2) and deprecate rule-2.
	patch2 := domain.CalibrationPatch{
		ShouldEvolve: true,
		Summary:      "合并泛化命名规则，废弃旧的暴力上限规则",
		RefineRules: []domain.CalibrationRuleRefinement{
			{
				TargetID:        "rule-1",
				TriggerPattern:  "常规循环索引 i/j/k 或常见缩写 idx",
				CalibrationRule: "不因常规循环索引缩写扣分，重点看函数拆分与重复逻辑",
			},
		},
		DeprecateRuleIDs: []string{"rule-2"},
	}
	v2 := ApplyCalibrationPatch(&v1, patch2, "10", "102", "202", 5)
	if v2.Version != 2 {
		t.Fatalf("expected version 2, got %d", v2.Version)
	}
	activeRules := v2.ActiveRules()
	if len(activeRules) != 1 || activeRules[0].ID != "rule-1" || activeRules[0].SupportCount != 2 {
		t.Fatalf("unexpected active rules after refine+deprecate: %+v", activeRules)
	}
	if len(activeRules[0].SourceReviewIDs) != 2 {
		t.Fatalf("expected 2 source review IDs, got %+v", activeRules[0].SourceReviewIDs)
	}

	// Capacity cap: adding 15 rules should cap active rules to maxActiveCalibrationRules.
	var manyRules []domain.CalibrationRule
	for i := 0; i < 15; i++ {
		manyRules = append(manyRules, domain.CalibrationRule{
			DimensionKey:    "quality",
			TriggerPattern:  fmt.Sprintf("pattern-%d", i),
			CalibrationRule: fmt.Sprintf("rule-%d", i),
		})
	}
	v3 := ApplyCalibrationPatch(&v2, domain.CalibrationPatch{
		ShouldEvolve: true,
		Summary:      "batch rules",
		AddRules:     manyRules,
	}, "10", "103", "203", 5)
	if got := len(v3.ActiveRules()); got != maxActiveCalibrationRules {
		t.Fatalf("expected active rules capped at %d, got %d", maxActiveCalibrationRules, got)
	}
	// rule-1 had SupportCount=2, so it must survive capping!
	foundRule1 := false
	for _, r := range v3.ActiveRules() {
		if r.ID == "rule-1" {
			foundRule1 = true
		}
	}
	if !foundRule1 {
		t.Fatalf("higher-support rule-1 should survive capacity cap")
	}
}

func TestValidateCalibrationPatchAndPromptFormatting(t *testing.T) {
	rubric := []domain.RubricItem{
		{Key: "correctness", Name: "功能", Weight: 45},
		{Key: "quality", Name: "质量", Weight: 20},
	}
	badPatch := domain.CalibrationPatch{
		ShouldEvolve: true,
		Summary:      "invalid dim",
		AddRules: []domain.CalibrationRule{
			{DimensionKey: "nonexistent", TriggerPattern: "x", CalibrationRule: "y"},
		},
	}
	if err := validateCalibrationPatch(&badPatch, rubric, nil); err == nil {
		t.Fatalf("expected error for unknown rubric dimensionKey")
	}

	mem := &domain.CalibrationMemory{
		Version: 3,
		Rules: []domain.CalibrationRule{
			{ID: "rule-1", DimensionKey: "quality", TriggerPattern: "i/j", CalibrationRule: "不扣分", Status: domain.CalibrationItemActive},
			{ID: "rule-2", DimensionKey: "quality", TriggerPattern: "old", CalibrationRule: "旧规则", Status: domain.CalibrationItemDeprecated},
		},
		AnalysisFocus: []domain.AnalysisFocusItem{
			{ID: "focus-1", Category: "robustness", CheckItem: "检查整型溢出", Status: domain.CalibrationItemActive},
		},
	}
	stage1Ctx := formatAnalysisFocusContext(mem)
	if !strings.Contains(stage1Ctx, "<analysis_focus_checklist>") || !strings.Contains(stage1Ctx, "检查整型溢出") {
		t.Fatalf("unexpected stage1 focus context: %s", stage1Ctx)
	}
	stage2Ctx := formatGradingCalibrationContext(mem)
	if !strings.Contains(stage2Ctx, "<calibration_memory>") || !strings.Contains(stage2Ctx, "rule-1") || strings.Contains(stage2Ctx, "rule-2") {
		t.Fatalf("unexpected stage2 calibration context (should exclude deprecated rule-2): %s", stage2Ctx)
	}
	sources := evaluationContextSources(domain.Assignment{Description: "desc", Rubric: rubric}, mem)
	hasCalibration := false
	for _, src := range sources {
		if src == "calibration_memory" {
			hasCalibration = true
		}
	}
	if !hasCalibration {
		t.Fatalf("expected calibration_memory in contextSources, got %v", sources)
	}
}
