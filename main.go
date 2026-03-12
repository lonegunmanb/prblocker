package main

import (
	"flag"
	"fmt"
	"os"
	"time"
)

func main() {
	owner := flag.String("owner", "", "GitHub repository owner (required)")
	repo := flag.String("repo", "", "GitHub repository name (required)")
	pr := flag.Int("pr", 0, "Pull request number (required)")
	commitSHA := flag.String("commit-sha", "", "Commit SHA to check (required)")
	interval := flag.Int("interval", 30, "Polling interval in seconds")
	token := flag.String("token", "", "GitHub token (defaults to GITHUB_TOKEN env var)")

	flag.Parse()

	if *owner == "" || *repo == "" || *pr == 0 || *commitSHA == "" {
		fmt.Fprintln(os.Stderr, "Error: --owner, --repo, --pr, and --commit-sha are required")
		flag.Usage()
		os.Exit(1)
	}

	if *token == "" {
		*token = os.Getenv("GITHUB_TOKEN")
	}
	if *token == "" {
		fmt.Fprintln(os.Stderr, "Error: GitHub token required via --token or GITHUB_TOKEN env var")
		os.Exit(1)
	}

	checker := NewChecker(*token, *owner, *repo, *commitSHA)
	pollInterval := time.Duration(*interval) * time.Second

	fmt.Printf("Watching PR #%d on %s/%s (commit: %s)\n", *pr, *owner, *repo, *commitSHA)
	fmt.Printf("Polling every %d seconds...\n\n", *interval)

	for {
		checkRuns, err := checker.FetchCheckRuns()
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error fetching check runs: %v\n", err)
			time.Sleep(pollInterval)
			continue
		}

		combinedStatus, err := checker.FetchCombinedStatus()
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error fetching commit status: %v\n", err)
			time.Sleep(pollInterval)
			continue
		}

		fmt.Printf("[%s] Polling...\n", time.Now().Format(time.RFC3339))
		PrintSummary(checkRuns, combinedStatus)

		outcome, msg := AggregateOutcome(checkRuns, combinedStatus)
		fmt.Printf("  => %s\n\n", msg)

		switch outcome {
		case OutcomeSuccess:
			fmt.Println("Result: SUCCESS - all checks passed")
			os.Exit(0)
		case OutcomeFailure:
			fmt.Println("Result: FAILURE - one or more checks failed")
			os.Exit(1)
		case OutcomePendingApproval:
			fmt.Println("Result: PENDING_APPROVAL - checks require approval")
			os.Exit(2)
		}

		time.Sleep(pollInterval)
	}
}
