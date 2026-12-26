package cmd

import (
	"testing"
	"time"
)

func TestEvaluateWatcherConnection(t *testing.T) {
	mw := &metaWatcher{threshold: time.Minute}
	events := []watcherEvent{{EventType: "connection_lost", Severity: "error"}}

	for _, tt := range []struct {
		name     string
		lastSeen time.Duration
		want     string
	}{
		{"reconnected", 0, "ok"},
		{"disconnected", 2 * time.Minute, "critical"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			w := watcherInfo{Name: "nas", Approved: true, LastSeenAt: time.Now().Add(-tt.lastSeen)}
			status, summary, _ := mw.evaluateWatcher(w, events)
			if status != tt.want {
				t.Errorf("status = %q (%s), want %q", status, summary, tt.want)
			}
		})
	}
}
