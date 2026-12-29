// Package githubattention provides the probe for GitHub pull requests that wait for
// the user.
package githubattention

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os/exec"
	"strings"
	"time"

	"github.com/jandubois/monitor/internal/probe"
)

// Name is the probe subcommand name.
const Name = "github-attention"

const (
	// runTimeout leaves the probe time to print a result before the watcher
	// kills it, which happens after 60 seconds by default.
	runTimeout     = 48 * time.Second
	requestTimeout = 10 * time.Second
	retryPause     = 5 * time.Second
	maxAttempts    = 4
)

const (
	reviewRequestsSearch = "is:open is:pr archived:false user-review-requested:@me"
	ownPRsSearch         = "is:open is:pr archived:false author:@me"
)

const searchQuery = `query($search: String!, $cursor: String, $withMergeable: Boolean!) {
  search(type: ISSUE, query: $search, first: 100, after: $cursor) {
    pageInfo { hasNextPage endCursor }
    nodes {
      ... on PullRequest {
        number
        title
        url
        isDraft
        repository { nameWithOwner }
        mergeable @include(if: $withMergeable)
      }
    }
  }
}`

type pullRequest struct {
	Number     int    `json:"number"`
	Title      string `json:"title"`
	URL        string `json:"url"`
	IsDraft    bool   `json:"isDraft"`
	Repository struct {
		NameWithOwner string `json:"nameWithOwner"`
	} `json:"repository"`
	Mergeable string `json:"mergeable"`
}

type searchResponse struct {
	Data struct {
		Search struct {
			PageInfo struct {
				HasNextPage bool   `json:"hasNextPage"`
				EndCursor   string `json:"endCursor"`
			} `json:"pageInfo"`
			Nodes []pullRequest `json:"nodes"`
		} `json:"search"`
	} `json:"data"`
	Errors []struct {
		Message string `json:"message"`
	} `json:"errors"`
}

// client queries GitHub's GraphQL API.
type client struct {
	endpoint string
	token    string
	pause    time.Duration // Between attempts
}

// GetDescription returns the probe description.
func GetDescription() probe.Description {
	return probe.Description{
		Name:            Name,
		Description:     "List GitHub review requests and your own PRs with merge conflicts",
		Version:         "1.0.0",
		Subcommand:      Name,
		DefaultName:     "GitHub attention",
		DefaultInterval: "15m",
		Arguments: probe.Arguments{
			Required: map[string]probe.ArgumentSpec{},
			Optional: map[string]probe.ArgumentSpec{
				"Token Command": {
					Type:        "string",
					Description: "Shell command that prints a GitHub token (default: GH_TOKEN, GITHUB_TOKEN, or 'gh auth token')",
				},
			},
		},
		Output: probe.OutputSchema{
			Metrics: map[string]probe.MetricSpec{
				"attention_count":   {Type: "integer", Unit: "count", Description: "Items waiting"},
				"review_requests":   {Type: "integer", Unit: "count", Description: "Review requests"},
				"conflicts":         {Type: "integer", Unit: "count", Description: "Own PRs with a merge conflict"},
				"unknown_mergeable": {Type: "integer", Unit: "count", Description: "Own PRs that GitHub hasn't checked for conflicts"},
			},
		},
	}
}

// Run executes the probe. It gets the token from tokenCommand if that is set,
// and uses token otherwise.
func Run(token, tokenCommand string) *probe.Result {
	ctx, cancel := context.WithTimeout(context.Background(), runTimeout)
	defer cancel()

	if tokenCommand != "" {
		var err error
		token, err = runTokenCommand(ctx, tokenCommand)
		if err != nil {
			return unknownResult(fmt.Sprintf("Token Command failed: %v", err))
		}
	}
	if token == "" {
		return unknownResult("No GitHub token: Token Command must be a shell command that prints one")
	}

	c := &client{endpoint: "https://api.github.com/graphql", token: token, pause: retryPause}
	return c.check(ctx)
}

// runTokenCommand returns the trimmed stdout of a shell command. Its errors
// include the command's stderr but never its stdout, which may hold the token.
func runTokenCommand(ctx context.Context, command string) (string, error) {
	var stdout, stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, "/bin/sh", "-c", command)
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	// A background process started by the command can keep the pipes open after
	// the shell has ended. Without WaitDelay, Run would wait for that process.
	cmd.WaitDelay = time.Second

	err := cmd.Run()
	// ErrWaitDelay means that the shell succeeded, but such a process still had
	// the pipes open.
	if err != nil && !errors.Is(err, exec.ErrWaitDelay) {
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return "", fmt.Errorf("%w: %s", err, msg)
		}
		return "", err
	}
	return strings.TrimSpace(stdout.String()), nil
}

func (c *client) check(ctx context.Context) *probe.Result {
	reviewRequests, err := c.search(ctx, reviewRequestsSearch, false)
	if err != nil {
		return unknownResult(fmt.Sprintf("Failed to get review requests: %v", err))
	}
	ownPRs, err := c.searchOwnPRs(ctx)
	if err != nil {
		return unknownResult(fmt.Sprintf("Failed to get your open PRs: %v", err))
	}
	return buildResult(reviewRequests, withMergeable(ownPRs, "CONFLICTING"), withMergeable(ownPRs, "UNKNOWN"))
}

// searchOwnPRs returns the user's open PRs. GitHub doesn't compute
// mergeable until a query asks for it, and answers UNKNOWN until it has the
// result. So searchOwnPRs asks again while any PR is UNKNOWN, up to maxAttempts
// times in all. If asking again fails or time runs out, it returns the last
// complete answer.
func (c *client) searchOwnPRs(ctx context.Context) ([]pullRequest, error) {
	prs, err := c.search(ctx, ownPRsSearch, true)
	if err != nil {
		return nil, err
	}
	for attempt := 1; attempt < maxAttempts && len(withMergeable(prs, "UNKNOWN")) > 0; attempt++ {
		if !c.wait(ctx) {
			break
		}
		latest, err := c.search(ctx, ownPRsSearch, true)
		if err != nil {
			break
		}
		prs = latest
	}
	return prs, nil
}

func withMergeable(prs []pullRequest, state string) []pullRequest {
	var matches []pullRequest
	for _, pr := range prs {
		if pr.Mergeable == state {
			matches = append(matches, pr)
		}
	}
	return matches
}

// search returns the PRs from all pages of a search.
func (c *client) search(ctx context.Context, search string, withMergeable bool) ([]pullRequest, error) {
	var prs []pullRequest
	variables := map[string]any{"search": search, "withMergeable": withMergeable}
	for {
		body, err := json.Marshal(map[string]any{"query": searchQuery, "variables": variables})
		if err != nil {
			return nil, err
		}
		data, err := c.post(ctx, body)
		if err != nil {
			return nil, err
		}
		var resp searchResponse
		if err := json.Unmarshal(data, &resp); err != nil {
			return nil, fmt.Errorf("decode response: %w", err)
		}
		if len(resp.Errors) > 0 {
			return nil, fmt.Errorf("GitHub reported an error: %s", resp.Errors[0].Message)
		}
		page := resp.Data.Search
		prs = append(prs, page.Nodes...)
		if !page.PageInfo.HasNextPage {
			return prs, nil
		}
		variables["cursor"] = page.PageInfo.EndCursor
	}
}

// post sends a request and repeats it after a transient failure.
func (c *client) post(ctx context.Context, body []byte) ([]byte, error) {
	for attempt := 1; ; attempt++ {
		data, transient, err := c.postOnce(ctx, body)
		if err == nil || !transient || attempt == maxAttempts || !c.wait(ctx) {
			return data, err
		}
	}
}

func (c *client) postOnce(ctx context.Context, body []byte) (data []byte, transient bool, err error) {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, false, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "monitor-probe")
	req.Header.Set("Authorization", "Bearer "+c.token)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, true, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		transient := resp.StatusCode >= 500 || resp.StatusCode == http.StatusTooManyRequests
		return nil, transient, fmt.Errorf("request failed: %s", resp.Status)
	}
	data, err = io.ReadAll(resp.Body)
	return data, err != nil, err
}

// wait pauses between attempts. It returns false if time runs out first.
func (c *client) wait(ctx context.Context) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(c.pause):
		return true
	}
}

func unknownResult(message string) *probe.Result {
	return &probe.Result{Status: probe.StatusUnknown, Message: message}
}

func buildResult(reviewRequests, conflicts, unknown []pullRequest) *probe.Result {
	status := probe.StatusOK
	summary := "No review requests or conflicts"
	var parts []string
	if n := len(reviewRequests); n > 0 {
		parts = append(parts, plural(n, "review request"))
	}
	if n := len(conflicts); n > 0 {
		parts = append(parts, plural(n, "conflict"))
	}
	if len(parts) > 0 {
		status = probe.StatusAttention
		summary = strings.Join(parts, ", ")
	}
	if n := len(unknown); n > 0 {
		summary += fmt.Sprintf(", %s not checked for conflicts", plural(n, "PR"))
	}

	var message strings.Builder
	message.WriteString(summary)
	writeGroup(&message, "Review requests:", reviewRequests)
	writeGroup(&message, "Conflicts:", conflicts)
	writeGroup(&message, "GitHub hasn't checked these for conflicts yet:", unknown)

	return &probe.Result{
		Status:  status,
		Summary: summary,
		Message: message.String(),
		Metrics: map[string]any{
			"attention_count":   len(reviewRequests) + len(conflicts),
			"review_requests":   len(reviewRequests),
			"conflicts":         len(conflicts),
			"unknown_mergeable": len(unknown),
		},
	}
}

func plural(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

func writeGroup(sb *strings.Builder, heading string, prs []pullRequest) {
	if len(prs) == 0 {
		return
	}
	fmt.Fprintf(sb, "\n\n%s\n", heading)
	for _, pr := range prs {
		fmt.Fprintf(sb, "\n- [%s#%d](%s) %s", pr.Repository.NameWithOwner, pr.Number, pr.URL, escapeTitle(pr.Title))
		if pr.IsDraft {
			sb.WriteString(" (draft)")
		}
	}
}

// escapeTitle makes a PR title show as plain text. Strangers write the titles,
// and the dashboard renders the Markdown and HTML in a message.
func escapeTitle(title string) string {
	var sb strings.Builder
	for _, r := range strings.Join(strings.Fields(title), " ") {
		if strings.ContainsRune("!\"#$%&'()*+,-./:;<=>?@[\\]^_`{|}~", r) {
			sb.WriteByte('\\')
		}
		sb.WriteRune(r)
	}
	return sb.String()
}
