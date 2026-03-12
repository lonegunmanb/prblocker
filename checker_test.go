package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

// mockHTTPClient implements HTTPClient for testing.
type mockHTTPClient struct {
	responses map[string]mockResponse
}

type mockResponse struct {
	statusCode int
	body       string
}

func (m *mockHTTPClient) Do(req *http.Request) (*http.Response, error) {
	key := req.URL.Path
	// strip query string for matching
	if idx := strings.Index(req.URL.RawQuery, "page="); idx >= 0 {
		// only match first page in tests
	}
	resp, ok := m.responses[key]
	if !ok {
		return &http.Response{
			StatusCode: 404,
			Body:       io.NopCloser(strings.NewReader(`{"message":"not found"}`)),
		}, nil
	}
	return &http.Response{
		StatusCode: resp.statusCode,
		Body:       io.NopCloser(strings.NewReader(resp.body)),
	}, nil
}

func newTestChecker(checkRunsBody, statusBody string) *Checker {
	owner, repo, sha := "testowner", "testrepo", "abc123"
	mock := &mockHTTPClient{
		responses: map[string]mockResponse{
			fmt.Sprintf("/repos/%s/%s/commits/%s/check-runs", owner, repo, sha): {200, checkRunsBody},
			fmt.Sprintf("/repos/%s/%s/commits/%s/status", owner, repo, sha):     {200, statusBody},
		},
	}
	return &Checker{
		client:    mock,
		baseURL:   "",
		token:     "fake",
		owner:     owner,
		repo:      repo,
		commitSHA: sha,
	}
}

func checkRunsJSON(runs []CheckRun) string {
	b, _ := json.Marshal(CheckRunsResponse{TotalCount: len(runs), CheckRuns: runs})
	return string(b)
}

func statusJSON(statuses []CommitStatus) string {
	state := "success"
	for _, s := range statuses {
		if s.State == "failure" || s.State == "error" {
			state = "failure"
			break
		}
		if s.State == "pending" {
			state = "pending"
		}
	}
	b, _ := json.Marshal(CombinedStatusResponse{State: state, Statuses: statuses})
	return string(b)
}

func TestAggregateOutcome_AllSuccess(t *testing.T) {
	runs := []CheckRun{
		{Name: "build", Status: "completed", Conclusion: "success"},
		{Name: "test", Status: "completed", Conclusion: "success"},
	}
	statuses := []CommitStatus{}
	outcome, msg := AggregateOutcome(runs, &CombinedStatusResponse{State: "success", Statuses: statuses})
	if outcome != OutcomeSuccess {
		t.Errorf("expected OutcomeSuccess, got %v (%s)", outcome, msg)
	}
}

func TestAggregateOutcome_Skipped(t *testing.T) {
	runs := []CheckRun{
		{Name: "build", Status: "completed", Conclusion: "success"},
		{Name: "optional", Status: "completed", Conclusion: "skipped"},
		{Name: "lint", Status: "completed", Conclusion: "neutral"},
	}
	outcome, msg := AggregateOutcome(runs, &CombinedStatusResponse{Statuses: nil})
	if outcome != OutcomeSuccess {
		t.Errorf("expected OutcomeSuccess, got %v (%s)", outcome, msg)
	}
}

func TestAggregateOutcome_Failure(t *testing.T) {
	runs := []CheckRun{
		{Name: "build", Status: "completed", Conclusion: "success"},
		{Name: "test", Status: "completed", Conclusion: "failure"},
	}
	outcome, msg := AggregateOutcome(runs, &CombinedStatusResponse{Statuses: nil})
	if outcome != OutcomeFailure {
		t.Errorf("expected OutcomeFailure, got %v (%s)", outcome, msg)
	}
}

func TestAggregateOutcome_TimedOut(t *testing.T) {
	runs := []CheckRun{
		{Name: "test", Status: "completed", Conclusion: "timed_out"},
	}
	outcome, _ := AggregateOutcome(runs, &CombinedStatusResponse{Statuses: nil})
	if outcome != OutcomeFailure {
		t.Errorf("expected OutcomeFailure for timed_out")
	}
}

func TestAggregateOutcome_Cancelled(t *testing.T) {
	runs := []CheckRun{
		{Name: "test", Status: "completed", Conclusion: "cancelled"},
	}
	outcome, _ := AggregateOutcome(runs, &CombinedStatusResponse{Statuses: nil})
	if outcome != OutcomeFailure {
		t.Errorf("expected OutcomeFailure for cancelled")
	}
}

func TestAggregateOutcome_ActionRequired(t *testing.T) {
	runs := []CheckRun{
		{Name: "deploy", Status: "completed", Conclusion: "action_required"},
	}
	outcome, msg := AggregateOutcome(runs, &CombinedStatusResponse{Statuses: nil})
	if outcome != OutcomePendingApproval {
		t.Errorf("expected OutcomePendingApproval, got %v (%s)", outcome, msg)
	}
}

func TestAggregateOutcome_Waiting(t *testing.T) {
	runs := []CheckRun{
		{Name: "deploy", Status: "waiting", Conclusion: ""},
	}
	outcome, msg := AggregateOutcome(runs, &CombinedStatusResponse{Statuses: nil})
	if outcome != OutcomePendingApproval {
		t.Errorf("expected OutcomePendingApproval for waiting status, got %v (%s)", outcome, msg)
	}
}

func TestAggregateOutcome_StillPending(t *testing.T) {
	runs := []CheckRun{
		{Name: "build", Status: "completed", Conclusion: "success"},
		{Name: "test", Status: "in_progress", Conclusion: ""},
	}
	outcome, _ := AggregateOutcome(runs, &CombinedStatusResponse{Statuses: nil})
	if outcome != OutcomePending {
		t.Errorf("expected OutcomePending while in_progress")
	}
}

func TestAggregateOutcome_NoChecks(t *testing.T) {
	outcome, _ := AggregateOutcome(nil, &CombinedStatusResponse{Statuses: nil})
	if outcome != OutcomePending {
		t.Errorf("expected OutcomePending when no checks found")
	}
}

func TestAggregateOutcome_CommitStatusFailure(t *testing.T) {
	statuses := []CommitStatus{
		{Context: "ci/lint", State: "failure"},
	}
	outcome, msg := AggregateOutcome(nil, &CombinedStatusResponse{State: "failure", Statuses: statuses})
	if outcome != OutcomeFailure {
		t.Errorf("expected OutcomeFailure from commit status, got %v (%s)", outcome, msg)
	}
}

func TestAggregateOutcome_CommitStatusPending(t *testing.T) {
	statuses := []CommitStatus{
		{Context: "ci/build", State: "success"},
		{Context: "ci/test", State: "pending"},
	}
	outcome, _ := AggregateOutcome(nil, &CombinedStatusResponse{State: "pending", Statuses: statuses})
	if outcome != OutcomePending {
		t.Errorf("expected OutcomePending from pending commit status")
	}
}

func TestAggregateOutcome_MixedCheckRunsAndStatuses(t *testing.T) {
	runs := []CheckRun{
		{Name: "build", Status: "completed", Conclusion: "success"},
	}
	statuses := []CommitStatus{
		{Context: "ci/lint", State: "success"},
	}
	outcome, msg := AggregateOutcome(runs, &CombinedStatusResponse{State: "success", Statuses: statuses})
	if outcome != OutcomeSuccess {
		t.Errorf("expected OutcomeSuccess for mixed passing, got %v (%s)", outcome, msg)
	}
}

func TestFetchCheckRuns(t *testing.T) {
	runs := []CheckRun{
		{Name: "build", Status: "completed", Conclusion: "success"},
	}
	checker := newTestChecker(checkRunsJSON(runs), statusJSON(nil))
	got, err := checker.FetchCheckRuns()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got) != 1 || got[0].Name != "build" {
		t.Errorf("unexpected check runs: %+v", got)
	}
}

func TestFetchCombinedStatus(t *testing.T) {
	statuses := []CommitStatus{
		{Context: "ci/test", State: "success"},
	}
	checker := newTestChecker(checkRunsJSON(nil), statusJSON(statuses))
	got, err := checker.FetchCombinedStatus()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got.Statuses) != 1 || got.Statuses[0].Context != "ci/test" {
		t.Errorf("unexpected status: %+v", got)
	}
}
