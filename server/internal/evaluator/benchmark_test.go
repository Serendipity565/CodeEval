package evaluator

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"codeeval/server/internal/config"
	"codeeval/server/internal/domain"
)

func benchmarkTestAssignment() domain.Assignment {
	return domain.Assignment{
		ID:                   "1",
		Title:                "两数之和",
		Language:             "C++",
		Description:          "返回和为 target 的两个下标。",
		KnowledgeBase:        "哈希表 O(n) 优于双重循环 O(n^2)。",
		LLMEvaluationEnabled: true,
		Rubric: []domain.RubricItem{
			{Key: "correctness", Name: "功能正确性", Description: "通过测试", Weight: 45},
			{Key: "robustness", Name: "鲁棒性", Description: "边界完整", Weight: 20},
			{Key: "quality", Name: "代码质量", Description: "清晰易读", Weight: 20},
			{Key: "efficiency", Name: "算法效率", Description: "O(n)", Weight: 15},
		},
	}
}

func TestBenchmarkEvaluateB0DoesNotZeroFillNonFunctionalDimensions(t *testing.T) {
	var cfg config.Config
	svc := NewService(cfg)
	assignment := benchmarkTestAssignment()
	exec := &domain.ExecutionEvidence{
		Language: "C++", CompileOK: true, Passed: 4, Total: 6, PassedWeight: 8, TotalWeight: 12,
	}
	detail := svc.EvaluateB0(assignment, "int main(){return 0;}", exec)
	ev := detail.Evaluation
	if ev.Provider != "rules" || !ev.Incomplete || ev.ModelCalls != 0 {
		t.Fatalf("unexpected B0 evaluation metadata: %+v", ev)
	}
	if ev.Dimensions[0].Unscored || !ev.Dimensions[0].Verified || ev.Dimensions[0].Score != 30 {
		t.Fatalf("expected functionality dimension scored 30 from 8/12*45: %+v", ev.Dimensions[0])
	}
	for i := 1; i < len(ev.Dimensions); i++ {
		if !ev.Dimensions[i].Unscored {
			t.Fatalf("expected non-functional dimension %d to stay unscored: %+v", i, ev.Dimensions[i])
		}
	}
}

func TestBenchmarkEvaluateB1AndB2ControlledCalls(t *testing.T) {
	var callNum atomic.Int32
	gradeJSON := `{"summary":"实现正确","strengths":["结构清晰"],"issues":["缺少注释"],"improvements":["补充注释"],"confidence":0.8,"dimensions":[{"key":"correctness","score":10,"evidence":"测试结果","suggestion":"保持","confidence":0.8,"verified":true,"evidenceType":"execution"},{"key":"robustness","score":18,"evidence":"处理了空输入","suggestion":"检查溢出","confidence":0.7,"verified":false,"evidenceType":"llm_inference"},{"key":"quality","score":17,"evidence":"命名清晰","suggestion":"增加注释","confidence":0.7,"verified":false,"evidenceType":"static"},{"key":"efficiency","score":15,"evidence":"unordered_map O(n)","suggestion":"保持","confidence":0.7,"verified":false,"evidenceType":"llm_inference"}]}`
	analysisJSON := `{"summary":"采用哈希表实现","strengths":["O(n) 查找"],"findings":[{"category":"maintainability","severity":"low","location":"main","evidence":"无注释","explanation":"建议补充注释"}],"limitations":[]}`

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := callNum.Add(1)
		var content string
		switch n {
		case 1:
			// B1 single-stage: 1st call returns invalid JSON to verify retry tracking
			content = `{"summary":""}`
		case 2:
			// B1 retry succeeds
			content = gradeJSON
		case 3:
			// B2 stage 1 analysis
			content = analysisJSON
		default:
			// B2 stage 2 grading
			content = gradeJSON
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{
				"finish_reason": "stop",
				"message":       map[string]any{"content": content},
			}},
		})
	}))
	defer server.Close()

	var cfg config.Config
	cfg.DeepSeek.BaseURL = server.URL
	cfg.DeepSeek.APIKey = "test-key"
	cfg.DeepSeek.Model = "deepseek-v4-flash"
	cfg.DeepSeek.TimeoutSecs = 10
	cfg.DeepSeek.MaxTokens = 2048
	cfg.DeepSeek.MaxCodeBytes = 100000
	svc := NewService(cfg)

	assignment := benchmarkTestAssignment()
	exec := &domain.ExecutionEvidence{
		Language: "C++", CompileOK: true, Passed: 6, Total: 6, PassedWeight: 12, TotalWeight: 12,
	}

	b1, err := svc.EvaluateB1(context.Background(), assignment, "int main(){return 0;}", exec)
	if err != nil {
		t.Fatalf("B1 failed: %v", err)
	}
	if b1.Evaluation.Provider != SingleStageProvider || b1.Evaluation.PromptVersion != SingleStagePromptVersion {
		t.Fatalf("unexpected B1 provider/prompt: %+v", b1.Evaluation)
	}
	if b1.Stage1Calls != 0 || b1.Stage2Calls != 2 || b1.Evaluation.ModelCalls != 2 {
		t.Fatalf("expected B1 retry count=2, got %+v", b1)
	}
	// Functionality score (10 from LLM) must be overridden by sandbox 12/12 * 45 = 45.
	if b1.Evaluation.Dimensions[0].Score != 45 || b1.Evaluation.Total != 45+18+17+15 {
		t.Fatalf("expected sandbox override to 45 (total 95), got dim=%d total=%d", b1.Evaluation.Dimensions[0].Score, b1.Evaluation.Total)
	}

	b2, err := svc.EvaluateB2(context.Background(), assignment, "int main(){return 0;}", exec)
	if err != nil {
		t.Fatalf("B2 failed: %v", err)
	}
	if b2.Evaluation.Provider != "deepseek-agent" || b2.Stage1Calls != 1 || b2.Stage2Calls != 1 || b2.Evaluation.ModelCalls != 2 {
		t.Fatalf("unexpected B2 result: %+v", b2)
	}
	if len(b2.Evaluation.Analysis) != 1 || b2.Evaluation.Total != 95 {
		t.Fatalf("expected B2 analysis findings and total 95: %+v", b2.Evaluation)
	}
}
