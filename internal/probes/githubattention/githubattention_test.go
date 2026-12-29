package githubattention

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jandubois/monitor/internal/probe"
)

const noPRs = `{"data":{"search":{"nodes":[]}}}`

// fakeGitHub answers each search with the next response from the list for that
// search, and repeats the last one. A response is a JSON body or an HTTP status code.
type fakeGitHub struct {
	reviewRequests []any
	ownPRs         []any
	cursors        []any // From the requests for ownPRs
	requests       int
}

func (f *fakeGitHub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.requests++
	var request struct {
		Variables map[string]any `json:"variables"`
	}
	_ = json.NewDecoder(r.Body).Decode(&request)

	responses := &f.reviewRequests
	if request.Variables["search"] == ownPRsSearch {
		responses = &f.ownPRs
		f.cursors = append(f.cursors, request.Variables["cursor"])
	}
	response := (*responses)[0]
	if len(*responses) > 1 {
		*responses = (*responses)[1:]
	}
	if status, ok := response.(int); ok {
		w.WriteHeader(status)
		return
	}
	_, _ = io.WriteString(w, response.(string))
}

func (f *fakeGitHub) check(t *testing.T, ctx context.Context, pause time.Duration) *probe.Result {
	t.Helper()
	server := httptest.NewServer(f)
	defer server.Close()
	c := &client{endpoint: server.URL, token: "test-token", pause: pause}
	return c.check(ctx)
}

func pr(number int, title, mergeable string, draft bool) string {
	return fmt.Sprintf(`{"number":%d,"title":%q,"url":"https://github.com/o/r/pull/%d","isDraft":%t,
		"repository":{"nameWithOwner":"o/r"},"mergeable":%q}`, number, title, number, draft, mergeable)
}

func page(prs ...string) string {
	return `{"data":{"search":{"nodes":[` + strings.Join(prs, ",") + `]}}}`
}

func assertResult(t *testing.T, result *probe.Result, status probe.Status, message string) {
	t.Helper()
	if result.Status != status {
		t.Errorf("status = %q, want %q", result.Status, status)
	}
	if result.Message != message {
		t.Errorf("message = %q, want %q", result.Message, message)
	}
}

func assertMetrics(t *testing.T, result *probe.Result, reviewRequests, conflicts, unknown int) {
	t.Helper()
	for name, want := range map[string]int{
		"attention_count":   reviewRequests + conflicts,
		"review_requests":   reviewRequests,
		"conflicts":         conflicts,
		"unknown_mergeable": unknown,
	} {
		if result.Metrics[name] != want {
			t.Errorf("%s = %v, want %d", name, result.Metrics[name], want)
		}
	}
}

func TestCheck(t *testing.T) {
	const conflict = "1 conflict\n\nConflicts:\n\n- [o/r#3](https://github.com/o/r/pull/3) Three"
	const nothing = "No review requests or conflicts"

	tests := []struct {
		name           string
		reviewRequests []any
		ownPRs         []any
		status         probe.Status
		message        string
		metrics        [3]int // Review requests, conflicts, unknown
		requests       int
	}{
		{
			name:           "both groups with drafts",
			reviewRequests: []any{page(pr(1, "One", "", false), pr(2, "Two", "", true))},
			ownPRs:         []any{page(pr(3, "Three", "CONFLICTING", true), pr(4, "Four", "MERGEABLE", false))},
			status:         probe.StatusAttention,
			message: "2 review requests, 1 conflict\n\nReview requests:\n\n" +
				"- [o/r#1](https://github.com/o/r/pull/1) One\n" +
				"- [o/r#2](https://github.com/o/r/pull/2) Two (draft)\n\nConflicts:\n\n" +
				"- [o/r#3](https://github.com/o/r/pull/3) Three (draft)",
			metrics:  [3]int{2, 1, 0},
			requests: 2,
		},
		{
			name:           "nothing waiting",
			reviewRequests: []any{noPRs},
			ownPRs:         []any{page(pr(4, "Four", "MERGEABLE", false))},
			status:         probe.StatusOK,
			message:        nothing,
			requests:       2,
		},
		{
			name:           "unknown resolves on the next attempt",
			reviewRequests: []any{noPRs},
			ownPRs:         []any{page(pr(3, "Three", "UNKNOWN", false)), page(pr(3, "Three", "CONFLICTING", false))},
			status:         probe.StatusAttention,
			message:        conflict,
			metrics:        [3]int{0, 1, 0},
			requests:       3,
		},
		{
			name:           "still unknown after the last attempt",
			reviewRequests: []any{noPRs},
			ownPRs:         []any{page(pr(3, "Three", "UNKNOWN", false))},
			status:         probe.StatusOK,
			message: nothing + ", 1 PR not checked for conflicts\n\nGitHub hasn't checked these for conflicts yet:\n\n" +
				"- [o/r#3](https://github.com/o/r/pull/3) Three",
			metrics:  [3]int{0, 0, 1},
			requests: 5,
		},
		{
			name:           "success after a transient failure",
			reviewRequests: []any{http.StatusBadGateway, noPRs},
			ownPRs:         []any{page(pr(3, "Three", "CONFLICTING", false))},
			status:         probe.StatusAttention,
			message:        conflict,
			metrics:        [3]int{0, 1, 0},
			requests:       3,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := &fakeGitHub{reviewRequests: tt.reviewRequests, ownPRs: tt.ownPRs}
			result := f.check(t, t.Context(), 0)
			assertResult(t, result, tt.status, tt.message)
			assertMetrics(t, result, tt.metrics[0], tt.metrics[1], tt.metrics[2])
			if f.requests != tt.requests {
				t.Errorf("requests = %d, want %d", f.requests, tt.requests)
			}
		})
	}
}

func TestCheckFailure(t *testing.T) {
	tests := []struct {
		name     string
		response any
		message  string
		requests int
	}{
		{"rejected token", http.StatusUnauthorized, "request failed: 401 Unauthorized", 1},
		{"server error persists", http.StatusBadGateway, "request failed: 502 Bad Gateway", maxAttempts},
		{"GraphQL errors", `{"data":null,"errors":[{"message":"first"},{"message":"second"}]}`,
			"GitHub reported an error: first", 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := &fakeGitHub{reviewRequests: []any{tt.response}}
			result := f.check(t, t.Context(), 0)
			assertResult(t, result, probe.StatusUnknown, "Failed to get review requests: "+tt.message)
			if f.requests != tt.requests {
				t.Errorf("requests = %d, want %d", f.requests, tt.requests)
			}
		})
	}
}

func TestCheckFetchesSecondPage(t *testing.T) {
	firstPage := `{"data":{"search":{"pageInfo":{"hasNextPage":true,"endCursor":"abc"},"nodes":[` +
		pr(1, "One", "CONFLICTING", false) + `]}}}`
	f := &fakeGitHub{
		reviewRequests: []any{noPRs},
		ownPRs:         []any{firstPage, page(pr(2, "Two", "CONFLICTING", false))},
	}
	assertMetrics(t, f.check(t, t.Context(), 0), 0, 2, 0)
	if len(f.cursors) != 2 || f.cursors[0] != nil || f.cursors[1] != "abc" {
		t.Errorf("cursors = %v, want [<nil> abc]", f.cursors)
	}
}

func TestCheckReportsLastAnswerWhenTimeRunsOut(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	f := &fakeGitHub{
		reviewRequests: []any{noPRs},
		ownPRs:         []any{page(pr(1, "One", "CONFLICTING", false), pr(2, "Two", "UNKNOWN", false))},
	}
	result := f.check(t, ctx, time.Hour)
	if result.Status != probe.StatusAttention {
		t.Errorf("status = %q, want %q", result.Status, probe.StatusAttention)
	}
	assertMetrics(t, result, 0, 1, 1)
}

func TestEscapeTitle(t *testing.T) {
	got := escapeTitle("<img src=x onerror=alert(1)> [a](http://b)\n\n- c")
	want := `\<img src\=x onerror\=alert\(1\)\> \[a\]\(http\:\/\/b\) \- c`
	if got != want {
		t.Errorf("escapeTitle() = %q, want %q", got, want)
	}
}

func TestFailingTokenCommandHidesStdout(t *testing.T) {
	result := Run("", "echo secret; echo reason >&2; exit 3")
	assertResult(t, result, probe.StatusUnknown, "Token Command failed: exit status 3: reason")
}
