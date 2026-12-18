package api

import (
	"net/http/httptest"
	"strings"
	"testing"

	"codeeval/server/internal/auth"
	"github.com/gin-gonic/gin"
)

func TestExportEndpointsEnforceRolesAndValidateInputs(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := &Handler{auth: auth.New("export-test-secret", 1)}
	router := gin.New()
	h.Register(router.Group("/api"))

	cases := []struct {
		role   string
		path   string
		status int
	}{
		{"student", "/api/assignments/1/export?format=xlsx", 403},
		{"student", "/api/assignments/1/export?format=csv", 403},
		{"student", "/api/courses/1/export?format=xlsx", 403},
		{"student", "/api/courses/1/export?format=csv", 403},
		{"teacher", "/api/assignments/invalid/export?format=xlsx", 400},
		{"teacher", "/api/assignments/0/export?format=xlsx", 400},
		{"teacher", "/api/assignments/1/export?format=pdf", 400},
		{"teacher", "/api/courses/invalid/export?format=csv", 400},
		{"teacher", "/api/courses/0/export?format=csv", 400},
		{"teacher", "/api/courses/1/export?format=xml", 400},
	}

	for _, tc := range cases {
		token, err := h.auth.Issue(1, tc.role, "测试用户")
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest("GET", tc.path, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != tc.status {
			t.Fatalf("GET %s as %s returned %d, want %d: %s", tc.path, tc.role, rec.Code, tc.status, rec.Body.String())
		}
	}
}

func TestSanitizeExportFilename(t *testing.T) {
	got := sanitizeExportFilename("  C++ / 第1次:作业? \n", "fallback")
	if strings.ContainsAny(got, "/:\\?\n") || got == "" {
		t.Fatalf("unsafe filename: %q", got)
	}
	if sanitizeExportFilename("   ", "fallback") != "fallback" {
		t.Fatalf("expected fallback for empty title")
	}
}
