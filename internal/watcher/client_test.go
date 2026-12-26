package watcher

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSendResultRetries(t *testing.T) {
	for _, tt := range []struct {
		name         string
		status       int // Answer to the first request
		wantRequests int
		wantErr      string
	}{
		{"client error", http.StatusForbidden, 1, "request failed with status 403: no\n"},
		{"server error", http.StatusInternalServerError, 2, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			requests := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests++
				if requests == 1 {
					http.Error(w, "no", tt.status)
				}
			}))
			defer server.Close()

			message := ""
			if err := NewClient(server.URL, "token").SendResult(t.Context(), &ResultRequest{}); err != nil {
				message = err.Error()
			}
			if requests != tt.wantRequests || message != tt.wantErr {
				t.Errorf("got %d requests and error %q, want %d and %q", requests, message, tt.wantRequests, tt.wantErr)
			}
		})
	}
}
