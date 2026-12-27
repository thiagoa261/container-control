package web

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHealthzAndSecurityHeaders(t *testing.T) {
	server := NewServer(Deps{})
	for path, status := range map[string]int{"/healthz": http.StatusOK, "/static/nao-existe": http.StatusNotFound} {
		response := httptest.NewRecorder()
		server.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
		if response.Code != status {
			t.Errorf("%s: status = %d", path, response.Code)
		}

		if got := response.Header().Get("Content-Security-Policy"); got != "default-src 'self'; frame-ancestors 'none'" {
			t.Errorf("%s: CSP = %q", path, got)
		}

		if got := response.Header().Get("X-Content-Type-Options"); got != "nosniff" {
			t.Errorf("%s: X-Content-Type-Options = %q", path, got)
		}
	}
}
