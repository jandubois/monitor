package notify

import (
	"slices"
	"testing"

	"github.com/jandubois/monitor/internal/probe"
)

func TestFormatStatusChangeToAttentionIsRecovery(t *testing.T) {
	msg := FormatStatusChange(&StatusChange{
		ProbeName: "Probe",
		OldStatus: probe.StatusCritical,
		NewStatus: probe.StatusAttention,
	})
	if msg.Priority != PriorityNormal {
		t.Errorf("expected normal priority, got %d", msg.Priority)
	}
	if want := []string{"attention", "recovery"}; !slices.Equal(msg.Tags, want) {
		t.Errorf("expected tags %v, got %v", want, msg.Tags)
	}
}
