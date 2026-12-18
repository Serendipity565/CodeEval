package evaluator

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"codeeval/server/internal/domain"
)

func TestHistoryUsesReviewedScoreAndOmitsIncompleteTotal(t *testing.T) {
	partial := &domain.Evaluation{Total: 30, Incomplete: true, Summary: "部分评分", Dimensions: []domain.DimensionScore{{Key: "quality", MaxScore: 100, Unscored: true}}}
	history := compactHistory([]domain.Submission{
		{Status: "graded", Evaluation: partial, Review: &domain.Review{Total: 87, Comment: "已根据代码复核", Dimensions: []domain.HumanScore{{Key: "quality", Score: 87, MaxScore: 100}}}},
		{Status: "needs_review", Evaluation: partial},
		{Status: "graded", Evaluation: &domain.Evaluation{Total: 0, Dimensions: []domain.DimensionScore{{Key: "quality", MaxScore: 100}}}},
	})
	if len(history) != 3 || history[0].Total == nil || *history[0].Total != 87 || !strings.Contains(history[0].Summary, "已根据代码复核") {
		t.Fatalf("teacher result missing from history: %+v", history)
	}
	if history[1].Total != nil || history[2].Total == nil || *history[2].Total != 0 {
		t.Fatalf("missing score confused with zero: %+v", history)
	}
	data, err := json.Marshal(history[1])
	if err != nil || strings.Contains(string(data), `"total"`) {
		t.Fatalf("partial total exposed to model: %s (%v)", data, err)
	}
	if partial.Total != 30 || partial.Summary != "部分评分" {
		t.Fatal("building history mutated original evaluation")
	}
}

func TestStage1TracksPreviousIssuesResolution(t *testing.T) {
	var prompts []string
	transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		var req chatRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatal(err)
		}
		prompts = append(prompts, req.Messages[1].Content)
		if len(prompts) == 1 {
			return jsonResponse(`{"summary":"已复核上次问题","strengths":["补充了空输入检查"],"findings":[],"limitations":[],"issueResolutions":[{"issue":"未检查空数组","status":"resolved","evidence":"第 3 行新增 if len(nums)==0 保护"}]}`), nil
		}
		return jsonResponse(`{"summary":"改进明显","strengths":["补充了空输入检查"],"issues":["可补充注释"],"improvements":["增加函数注释"],"confidence":0.8,"dimensions":[{"key":"quality","score":90,"evidence":"逻辑清晰","suggestion":"补充注释","confidence":0.8,"verified":false,"evidenceType":"static"}]}`), nil
	})
	client := NewDeepSeekClient("https://example.invalid", "key", "model", 2, 256)
	client.httpClient.Transport = transport
	assignment := domain.Assignment{Title: "测试", Language: "Go", Rubric: []domain.RubricItem{{Key: "quality", Name: "代码质量", Weight: 100}}}
	history := []domain.Submission{{
		ID:          "1",
		SubmittedAt: time.Now().Add(-time.Hour),
		Evaluation:  &domain.Evaluation{Summary: "旧评价", Issues: []string{"未检查空数组"}},
	}}
	res, err := client.Evaluate(context.Background(), assignment, "package main\nfunc main(){}\n", history)
	if err != nil {
		t.Fatal(err)
	}
	if len(prompts) != 2 || !strings.Contains(prompts[0], "<previous_issues>") || !strings.Contains(prompts[0], "未检查空数组") {
		t.Fatalf("expected Stage 1 prompt to contain previous_issues, got: %v", prompts)
	}
	if len(res.IssueResolutions) != 1 || res.IssueResolutions[0].Status != "resolved" {
		t.Fatalf("expected issueResolutions persisted on evaluation, got: %+v", res.IssueResolutions)
	}
}
