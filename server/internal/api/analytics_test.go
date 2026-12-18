package api

import (
	"net/http/httptest"
	"testing"

	"codeeval/server/internal/auth"
	"github.com/gin-gonic/gin"
)

func TestAnalyticsEndpointsEnforceRolesAndValidateIDs(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := &Handler{auth: auth.New("analytics-test-secret", 1)}
	router := gin.New()
	h.Register(router.Group("/api"))

	cases := []struct {
		role   string
		path   string
		status int
	}{
		{"student", "/api/courses/1/analytics", 403},
		{"student", "/api/assignments/1/analytics", 403},
		{"teacher", "/api/courses/invalid/analytics", 400},
		{"teacher", "/api/courses/0/analytics", 400},
		{"teacher", "/api/assignments/invalid/analytics", 400},
		{"teacher", "/api/assignments/0/analytics", 400},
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
