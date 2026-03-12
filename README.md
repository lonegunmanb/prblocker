# prblocker

A Go CLI tool that blocks (polls) until a PR's CI checks for a specific commit reach a terminal state.

## Exit codes

| Code | Meaning |
|------|---------|
| 0 | **success** — all checks completed with success/skipped/neutral |
| 1 | **failure** — at least one check failed, timed out, or was cancelled |
| 2 | **pending_approval** — a check requires manual action or environment approval |

## Usage

```sh
prblocker --owner <owner> --repo <repo> --pr <number> --commit-sha <sha> [--interval 30] [--token <token>]
```

### Flags

| Flag | Required | Default | Description |
|------|----------|---------|-------------|
| `--owner` | ✅ | — | GitHub repository owner |
| `--repo` | ✅ | — | GitHub repository name |
| `--pr` | ✅ | — | Pull request number |
| `--commit-sha` | ✅ | — | Commit SHA to watch |
| `--interval` | ❌ | `30` | Polling interval in seconds |
| `--token` | ❌ | `$GITHUB_TOKEN` | GitHub personal access token |

### Example

```sh
export GITHUB_TOKEN=ghp_...
prblocker --owner myorg --repo myrepo --pr 42 --commit-sha abc1234 --interval 15
```

## How it works

1. Polls `GET /repos/{owner}/{repo}/commits/{sha}/check-runs` and `GET /repos/{owner}/{repo}/commits/{sha}/status` every `--interval` seconds.
2. Combines check runs and commit statuses to determine the overall outcome:
   - Any check with `conclusion: action_required` or `status: waiting` → exit 2 (pending_approval)
   - Any check with `conclusion: failure | timed_out | cancelled` or status `failure | error` → exit 1 (failure)
   - All checks completed with `success | skipped | neutral` → exit 0 (success)
   - Otherwise, keeps polling.
3. Prints a status summary on each poll cycle.

## GitHub Actions test workflows

| Workflow | Trigger | Purpose |
|----------|---------|---------|
| `ci.yml` | push + PR | Build, vet, and test the Go code |
| `test-success.yml` | PR | Always-succeeding jobs (`test-success-1`, `test-success-2`) |
| `test-fail.yml` | PR | Controlled failure based on `test-config.json` |
| `test-approval.yml` | PR | Requires `needs-approval` environment (manual gate) |

To trigger a failure via `test-fail.yml`, set `test-config.json` to:

```json
{"should_fail": true}
```

## Building

```sh
go build -o prblocker .
```

## Testing

```sh
go test ./...
```
