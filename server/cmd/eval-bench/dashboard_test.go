package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDashboardStoreAndHTTP(t *testing.T) {
	root := filepath.Join("..", "..", "eval-bench-data")
	if _, err := os.Stat(root); err != nil {
		t.Skip("eval-bench-data not present")
	}
	store, err := newDashboardStore(root)
	if err != nil {
		t.Fatalf("newDashboardStore: %v", err)
	}
	if len(store.items) == 0 {
		// Even before any experiment writes summary.json, the dashboard & /api/datasets must serve cleanly.
		h := store.httpHandler()
		req := httptest.NewRequest(http.MethodGet, "/api/datasets", nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /api/datasets status=%d", rec.Code)
		}
		var dsResp DatasetsResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &dsResp); err != nil {
			t.Fatalf("decode datasets: %v", err)
		}
		if len(dsResp.Datasets) == 0 {
			t.Fatalf("expected at least 1 local dataset under %s", root)
		}
		req = httptest.NewRequest(http.MethodGet, "/api/jobs", nil)
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /api/jobs status=%d", rec.Code)
		}
		return
	}

	h := store.httpHandler()

	// 1. Index HTML
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "CodeEval") {
		t.Fatalf("GET / unexpected status=%d", rec.Code)
	}

	// 2. Static assets
	for _, asset := range []string{"/assets/styles.css", "/assets/app.js"} {
		req = httptest.NewRequest(http.MethodGet, asset, nil)
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK || rec.Body.Len() < 100 {
			t.Fatalf("GET %s failed: status=%d len=%d", asset, rec.Code, rec.Body.Len())
		}
	}

	// 3. List experiments
	req = httptest.NewRequest(http.MethodGet, "/api/experiments", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/experiments status=%d", rec.Code)
	}
	var listResp struct {
		Experiments []ExperimentSummaryItem `json:"experiments"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listResp); err != nil {
		t.Fatalf("decode experiments: %v", err)
	}
	if len(listResp.Experiments) != len(store.items) {
		t.Fatalf("experiments count mismatch: got %d want %d", len(listResp.Experiments), len(store.items))
	}

	// 4. Load each discovered experiment + first sample detail
	for _, exp := range listResp.Experiments {
		req = httptest.NewRequest(http.MethodGet, "/api/experiment?id="+exp.ID, nil)
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /api/experiment?id=%s status=%d", exp.ID, rec.Code)
		}
		var payload DashboardPayload
		if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
			t.Fatalf("decode payload %s: %v", exp.ID, err)
		}
		if len(payload.Samples) == 0 {
			t.Fatalf("experiment %s has 0 samples", exp.ID)
		}
		if payload.Agreement == nil || payload.Agreement.PairedCount == 0 {
			t.Fatalf("experiment %s missing B1 vs B2 agreement stats", exp.ID)
		}

		sid := payload.Samples[0].SampleID
		req = httptest.NewRequest(http.MethodGet, "/api/sample?id="+exp.ID+"&sample="+sid, nil)
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /api/sample %s/%s status=%d", exp.ID, sid, rec.Code)
		}
		var detail DashboardSampleDetail
		if err := json.Unmarshal(rec.Body.Bytes(), &detail); err != nil {
			t.Fatalf("decode sample detail: %v", err)
		}
		if strings.TrimSpace(detail.Code) == "" {
			t.Fatalf("sample %s/%s expected non-empty source code", exp.ID, sid)
		}
		// Ensure hidden test inputs are stripped
		if detail.Execution != nil {
			for _, tc := range detail.Execution.Results {
				if tc.Hidden && (tc.Input != "" || tc.Expected != "" || tc.Actual != "") {
					t.Fatalf("hidden test case %q leaked IO fields", tc.Name)
				}
			}
		}
	}

	// 5. Export standalone single-file HTML
	tmpHTML := filepath.Join(t.TempDir(), "bench-report.html")
	if err := store.exportStandaloneHTML(tmpHTML, ""); err != nil {
		t.Fatalf("exportStandaloneHTML: %v", err)
	}
	raw, err := os.ReadFile(tmpHTML)
	if err != nil {
		t.Fatalf("read exported html: %v", err)
	}
	text := string(raw)
	if !strings.Contains(text, "window.__BENCH_BUNDLE__") || strings.Contains(text, `src="/assets/app.js"`) {
		t.Fatalf("exported standalone HTML was not properly inlined")
	}
}

func TestCorrelationHelpers(t *testing.T) {
	xs := []float64{10, 20, 30, 40, 50}
	ys := []float64{12, 22, 32, 42, 52}
	if r := pearsonFloat(xs, ys); r < 0.9999 {
		t.Fatalf("expected pearson ~1.0, got %f", r)
	}
	if rho := spearmanFloat(xs, ys); rho < 0.9999 {
		t.Fatalf("expected spearman ~1.0, got %f", rho)
	}
}

func TestJobProgressParserAndSanitize(t *testing.T) {
	var snap JobSnapshot
	updateJobProgress(&snap, "[Phase 1/2] Running sandbox for 180/180 samples (cached: 0)...")
	if snap.Total != 180 || !strings.Contains(snap.Phase, "Phase 1/2") {
		t.Fatalf("phase 1 parse failed: %+v", snap)
	}
	updateJobProgress(&snap, "  [sandbox 45/180] S045 (A05) passed=8/8 (510ms)")
	if snap.Completed != 45 || snap.Percent != 25 {
		t.Fatalf("sandbox step parse failed: %+v", snap)
	}
	updateJobProgress(&snap, "[Phase 2/2] Executing 720 evaluation tasks (arms=B0,B1,B2, repeat=3, concurrency=4)...")
	if snap.Total != 720 || snap.Completed != 0 {
		t.Fatalf("phase 2 parse failed: %+v", snap)
	}
	updateJobProgress(&snap, "  [180/720] S060 B1#run1 OK total=88 calls=1 retry=false llm=5200ms e2e=6400ms")
	if snap.Completed != 180 || snap.Percent != 25 {
		t.Fatalf("eval step parse failed: %+v", snap)
	}
	if got := sanitizeExpName("../bad name/exp_01!"); got != "badnameexp_01" {
		t.Fatalf("sanitizeExpName unexpected: %q", got)
	}
}
