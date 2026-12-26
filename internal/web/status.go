package web

import (
	"time"

	"github.com/jandubois/monitor/internal/probe"
)

// probeState holds the values that determine a probe's status.
type probeState struct {
	lastStatus     probe.Status // Empty if the probe doesn't have results yet
	enabled        bool
	nextRunAt      time.Time // Zero if the probe isn't scheduled
	timeoutSeconds int
	interval       string
	openIncidents  int
}

// status returns the probe's status, the status that it would have without open
// incidents (condition), and whether the probe is overdue. The condition is empty
// if the probe doesn't have results yet and isn't overdue. The status is then
// empty too, unless the probe has an open incident.
func (p probeState) status(now time.Time) (status, condition probe.Status, overdue bool) {
	var late time.Duration
	if p.enabled && !p.nextRunAt.IsZero() {
		late = now.Sub(p.nextRunAt)
	}
	// A run can start late and then take up to its timeout before the result arrives.
	overdue = late > 3*time.Duration(p.timeoutSeconds)*time.Second

	condition = p.lastStatus
	if overdue && condition != probe.StatusCritical && condition != probe.StatusWarning {
		condition = probe.StatusWarning
		if interval, err := parseInterval(p.interval); err == nil && interval > 0 && late > interval {
			condition = probe.StatusCritical
		}
	}

	status = condition
	if p.openIncidents > 0 {
		status = probe.StatusCritical
	}
	return status, condition, overdue
}

// isAlarm returns whether the condition is an alarm that the user can acknowledge.
func isAlarm(condition probe.Status) bool {
	switch condition {
	case probe.StatusCritical, probe.StatusWarning, probe.StatusUnknown:
		return true
	}
	return false
}
