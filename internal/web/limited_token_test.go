package web

import (
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"
)

func TestLimitedToken(t *testing.T) {
	a := newAPITest(t)
	a.server.config.LimitedToken = "limited-token"
	a.exec(t, `INSERT INTO notification_channels (id, name, type, config) VALUES (1, 'n', 'ntfy', '{"token": "channel-token"}')`)
	a.exec(t, `UPDATE probe_configs SET notification_channels = '[1]'`)
	a.pushIncidents(t, 1, 0, `[{"key": "A", "summary": "s"}]`)
	a.pushResult(t, 1, "critical", "null")

	// Request bodies of the routes that accept the limited token
	allowed := map[string]string{
		"GET /api/probe-configs":                     "",
		"GET /api/probe-configs/{id}":                "",
		"GET /api/probe-configs/{id}/incidents":      "",
		"GET /api/results":                           "",
		"GET /api/results/{config_id}":               "",
		"GET /api/results/{config_id}/changes":       "",
		"GET /api/watchers":                          "",
		"GET /api/watchers/{id}":                     "",
		"PUT /api/probe-configs/{id}/acknowledge":    `{"status": "critical"}`,
		"DELETE /api/probe-configs/{id}/acknowledge": "",
		"PUT /api/incidents/{id}/acknowledge":        "",
		"POST /api/probe-configs/{id}/run":           "",
		"PUT /api/probe-configs/{id}/enabled":        `{"enabled": true}`,
	}

	// http.ServeMux can't list its patterns, so take them from the source.
	source, err := os.ReadFile("server.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, match := range regexp.MustCompile(`mux\.Handle(?:Func)?\("([^"]+)"`).FindAllStringSubmatch(string(source), -1) {
		route := match[1]
		if route == "/" || route == "GET /api/health" || strings.Contains(route, " /api/push/") {
			continue
		}
		method, path, _ := strings.Cut(regexp.MustCompile(`{\w+}`).ReplaceAllString(route, "1"), " ")
		if code, _ := a.request(t, method, path, "unknown-token", ""); code != http.StatusUnauthorized {
			t.Errorf("%s with an unknown token: got %d, want 401", route, code)
		}

		want := http.StatusForbidden
		body, ok := allowed[route]
		if ok {
			want = http.StatusOK
			delete(allowed, route)
		}
		code, response := a.request(t, method, path, "limited-token", body)
		if code != want {
			t.Errorf("%s: got %d %s, want %d", route, code, response, want)
		}
		if strings.Contains(response, "-token") {
			t.Errorf("%s returns a token: %s", route, response)
		}
	}
	if len(allowed) > 0 {
		t.Errorf("routes not found in server.go: %v", allowed)
	}
}

func TestEmptyTokenIsRejectedWithoutLimitedToken(t *testing.T) {
	a := newAPITest(t)
	for _, header := range []string{"", "Bearer", "Bearer "} {
		// An HTTP client would strip the trailing space, so call the handler directly.
		req := httptest.NewRequest("GET", "/api/probe-configs", nil)
		req.Header.Set("Authorization", header)
		w := httptest.NewRecorder()
		a.server.routes().ServeHTTP(w, req)
		if w.Code != http.StatusUnauthorized {
			t.Errorf("Authorization %q: got %d, want 401", header, w.Code)
		}
	}
}
