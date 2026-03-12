package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"
)

// Outcome represents the terminal state of CI checks.
type Outcome int

const (
	OutcomePending         Outcome = -1
	OutcomeSuccess         Outcome = 0
	OutcomeFailure         Outcome = 1
	OutcomePendingApproval Outcome = 2
)

// CheckRun represents a single GitHub Actions check run.
type CheckRun struct {
	Name       string `json:"name"`
	Status     string `json:"status"`
	Conclusion string `json:"conclusion"`
}

// CheckRunsResponse is the API response for listing check runs.
type CheckRunsResponse struct {
	TotalCount int        `json:"total_count"`
	CheckRuns  []CheckRun `json:"check_runs"`
}

// CommitStatus represents a single commit status context.
type CommitStatus struct {
	Context string `json:"context"`
	State   string `json:"state"`
}

// CombinedStatusResponse is the API response for combined commit status.
type CombinedStatusResponse struct {
	State    string         `json:"state"`
	Statuses []CommitStatus `json:"statuses"`
}

// HTTPClient is an interface for making HTTP requests (enables mocking in tests).
type HTTPClient interface {
	Do(req *http.Request) (*http.Response, error)
}

// Checker polls GitHub for check runs and commit statuses.
type Checker struct {
	client    HTTPClient
	baseURL   string
	token     string
	owner     string
	repo      string
	commitSHA string
}

// NewChecker creates a Checker with the real HTTP client.
func NewChecker(token, owner, repo, commitSHA string) *Checker {
	return &Checker{
		client:    &http.Client{Timeout: 30 * time.Second},
		baseURL:   "https://api.github.com",
		token:     token,
		owner:     owner,
		repo:      repo,
		commitSHA: commitSHA,
	}
}

func (c *Checker) get(url string, out interface{}) error {
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")

	resp, err := c.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		return fmt.Errorf("GitHub API returned %d for %s", resp.StatusCode, url)
	}

	return json.NewDecoder(resp.Body).Decode(out)
}

// FetchCheckRuns retrieves all check runs for the commit (handles pagination).
func (c *Checker) FetchCheckRuns() ([]CheckRun, error) {
	var all []CheckRun
	page := 1
	for {
		url := fmt.Sprintf("%s/repos/%s/%s/commits/%s/check-runs?per_page=100&page=%d",
			c.baseURL, c.owner, c.repo, c.commitSHA, page)
		var resp CheckRunsResponse
		if err := c.get(url, &resp); err != nil {
			return nil, err
		}
		all = append(all, resp.CheckRuns...)
		if len(all) >= resp.TotalCount || len(resp.CheckRuns) == 0 {
			break
		}
		page++
	}
	return all, nil
}

// FetchCombinedStatus retrieves combined commit statuses.
func (c *Checker) FetchCombinedStatus() (*CombinedStatusResponse, error) {
	url := fmt.Sprintf("%s/repos/%s/%s/commits/%s/status",
		c.baseURL, c.owner, c.repo, c.commitSHA)
	var resp CombinedStatusResponse
	if err := c.get(url, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

// AggregateOutcome combines check runs and commit statuses into a single Outcome.
// It also prints a summary to stdout.
func AggregateOutcome(checkRuns []CheckRun, combined *CombinedStatusResponse) (Outcome, string) {
	total := len(checkRuns) + len(combined.Statuses)
	if total == 0 {
		return OutcomePending, "No checks found yet, waiting..."
	}

	completedSuccess := 0

	for _, cr := range checkRuns {
		switch cr.Status {
		case "waiting", "pending":
			// Waiting for environment approval or queued
			if cr.Status == "waiting" {
				return OutcomePendingApproval, fmt.Sprintf("Check '%s' is waiting for approval", cr.Name)
			}
		case "completed":
			switch cr.Conclusion {
			case "action_required":
				return OutcomePendingApproval, fmt.Sprintf("Check '%s' requires action", cr.Name)
			case "failure", "timed_out", "cancelled":
				return OutcomeFailure, fmt.Sprintf("Check '%s' failed with conclusion '%s'", cr.Name, cr.Conclusion)
			case "success", "skipped", "neutral":
				completedSuccess++
			default:
				// unknown conclusion, treat as pending
			}
		// in_progress, queued, requested — still running
		}
	}

	for _, s := range combined.Statuses {
		switch s.State {
		case "failure", "error":
			return OutcomeFailure, fmt.Sprintf("Status '%s' is '%s'", s.Context, s.State)
		case "success":
			completedSuccess++
		case "pending":
			// still pending
		}
	}

	if completedSuccess == total {
		return OutcomeSuccess, "All checks passed"
	}

	return OutcomePending, fmt.Sprintf("%d/%d checks completed successfully, waiting...", completedSuccess, total)
}

// PrintSummary prints check run and status details to stdout.
func PrintSummary(checkRuns []CheckRun, combined *CombinedStatusResponse) {
	fmt.Printf("  Check runs (%d):\n", len(checkRuns))
	for _, cr := range checkRuns {
		if cr.Status == "completed" {
			fmt.Printf("    [%s] %s -> %s\n", cr.Status, cr.Name, cr.Conclusion)
		} else {
			fmt.Printf("    [%s] %s\n", cr.Status, cr.Name)
		}
	}
	fmt.Printf("  Commit statuses (%d):\n", len(combined.Statuses))
	for _, s := range combined.Statuses {
		fmt.Printf("    [%s] %s\n", s.State, s.Context)
	}
}
