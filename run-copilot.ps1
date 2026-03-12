$tcpClient = New-Object System.Net.Sockets.TcpClient
$tcpClient.Connect("127.0.0.1", 56868)
$stream = $tcpClient.GetStream()
$writer = New-Object System.IO.StreamWriter($stream)
$writer.AutoFlush = $true
$reader = New-Object System.IO.StreamReader($stream)

# Initialize
$init = '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":1,"capabilities":{},"clientInfo":{"name":"openclaw-laifu","version":"1.0"}}}'
$writer.WriteLine($init)
Start-Sleep -Seconds 2
$initResp = $reader.ReadLine()
Write-Host "[INIT] $initResp"

# Create session
$newSession = '{"jsonrpc":"2.0","id":2,"method":"session/new","params":{"cwd":"C:\\project\\prblocker","mcpServers":[]}}'
$writer.WriteLine($newSession)
Start-Sleep -Seconds 3
$sessionResp = $reader.ReadLine()
$sessionObj = $sessionResp | ConvertFrom-Json
$sessionId = $sessionObj.result.sessionId
Write-Host "[SESSION] $sessionId"

# Set model
$setModel = @{jsonrpc="2.0";id=3;method="session/set_model";params=@{sessionId=$sessionId;modelId="claude-sonnet-4.6"}} | ConvertTo-Json -Compress
$writer.WriteLine($setModel)
Start-Sleep -Seconds 2
$modelResp = $reader.ReadLine()
Write-Host "[MODEL SET] $modelResp"

# Task prompt
$taskText = @"
You are building a Go CLI tool called prblocker in this repository (github.com/lonegunmanb/prblocker).

## What it does
A CLI that blocks (polls) until a PR's CI checks for a specific commit reach a terminal state, then exits with one of three outcomes:
- success (exit code 0): all checks are either successful or skipped
- failure (exit code 1): at least one check failed
- pending_approval (exit code 2): checks require approval (e.g. environment protection rules, waiting for review)

## CLI interface
prblocker --owner <owner> --repo <repo> --pr <number> --commit-sha <sha> [--interval 30] [--token <token>]
- --owner, --repo, --pr, --commit-sha are required
- --token defaults to GITHUB_TOKEN env var
- --interval polling interval in seconds, default 30

## Core logic
1. Poll GitHub API: GET /repos/{owner}/{repo}/commits/{sha}/check-runs and GET /repos/{owner}/{repo}/commits/{sha}/status
2. Combine both Check Runs and Commit Statuses
3. Terminal conditions:
   - If any check has conclusion action_required -> exit 2 (pending_approval)
   - If any check failed/timed_out/cancelled -> exit 1 (failure)
   - If ALL checks are completed with success/skipped/neutral -> exit 0 (success)
   - Otherwise keep polling
4. Also check: if any check_run has status waiting (environment protection / deployment approval), treat as pending_approval (exit 2)
5. Print status summary each poll cycle to stdout

## GitHub Actions for testing
Create these workflow files:

### .github/workflows/ci.yml
Basic CI: go build, go test, go vet. Runs on push and PR.

### .github/workflows/test-success.yml
A test workflow that always succeeds. Triggered on PR only. Has two jobs: test-success-1 and test-success-2, each just runs echo success.

### .github/workflows/test-fail.yml
A test workflow triggered on PR only. Has a job test-controlled-fail that reads a file test-config.json from the PR branch. If test-config.json contains should_fail: true, the job exits 1. Otherwise exits 0. This lets us control failure from the PR branch content.

### .github/workflows/test-approval.yml
A workflow triggered on PR only. Has a job that requires environment needs-approval (which we will configure to require manual approval). This tests the pending_approval scenario.

### test-config.json
Default content: {"should_fail": false}

## Project structure
prblocker/
  main.go          - CLI entry point (flag parsing, run loop)
  checker.go       - GitHub API client, check aggregation logic
  checker_test.go  - Unit tests with mocked HTTP
  go.mod
  go.sum
  test-config.json
  .github/workflows/ci.yml
  .github/workflows/test-success.yml
  .github/workflows/test-fail.yml
  .github/workflows/test-approval.yml
  README.md

## Requirements
- Use only stdlib for HTTP, just net/http with Bearer token header. Keep deps minimal.
- No cobra/viper, just flag package
- Unit tests must cover the aggregation logic (mock the HTTP responses)
- go mod init github.com/lonegunmanb/prblocker is already done
- Make sure go build ./... and go test ./... pass before you are done
- git add all files, git commit, git push to origin main
- Do all of this now.
"@

$promptMsg = @{jsonrpc="2.0";id=4;method="session/prompt";params=@{sessionId=$sessionId;prompt=@(@{type="text";text=$taskText})}} | ConvertTo-Json -Compress -Depth 10
$writer.WriteLine($promptMsg)

# Stream responses
$timeout = [DateTime]::Now.AddMinutes(20)
while ([DateTime]::Now -lt $timeout) {
    if ($stream.DataAvailable) {
        $line = $reader.ReadLine()
        if ($line) {
            $msg = $line | ConvertFrom-Json -ErrorAction SilentlyContinue
            if (-not $msg) { continue }
            
            if ($msg.method -eq "session/update") {
                $update = $msg.params.update
                if ($update.sessionUpdate -eq "agent_message_chunk" -and $update.content.type -eq "text") {
                    Write-Host $update.content.text -NoNewline
                }
                elseif ($update.sessionUpdate -eq "tool_call") {
                    Write-Host "`n[TOOL] $($update.toolName)" -ForegroundColor Yellow
                }
            }
            elseif ($msg.id -and $msg.method) {
                # Agent request
                if ($msg.method -eq "session/request_permission") {
                    $resp = @{jsonrpc="2.0";id=$msg.id;result=@{approved=$true}} | ConvertTo-Json -Compress
                    $writer.WriteLine($resp)
                    Write-Host "`n[APPROVED] permission" -ForegroundColor Green
                }
                elseif ($msg.method -eq "fs/read_text_file") {
                    try {
                        $content = Get-Content -Path $msg.params.path -Raw -ErrorAction Stop
                        $resp = @{jsonrpc="2.0";id=$msg.id;result=@{text=$content}} | ConvertTo-Json -Compress
                    } catch {
                        $resp = @{jsonrpc="2.0";id=$msg.id;error=@{code=-32000;message="File not found"}} | ConvertTo-Json -Compress
                    }
                    $writer.WriteLine($resp)
                }
                elseif ($msg.method -eq "fs/write_text_file") {
                    $resp = @{jsonrpc="2.0";id=$msg.id;result=@{}} | ConvertTo-Json -Compress
                    $writer.WriteLine($resp)
                }
                elseif ($msg.method -eq "terminal/create") {
                    Write-Host "`n[TERMINAL] $($msg.params.command)" -ForegroundColor Cyan
                    $resp = @{jsonrpc="2.0";id=$msg.id;result=@{terminalId="term-1"}} | ConvertTo-Json -Compress
                    $writer.WriteLine($resp)
                }
                elseif ($msg.method -eq "terminal/wait_for_exit") {
                    $resp = @{jsonrpc="2.0";id=$msg.id;result=@{exitCode=0}} | ConvertTo-Json -Compress
                    $writer.WriteLine($resp)
                }
                elseif ($msg.method -eq "terminal/kill" -or $msg.method -eq "terminal/release") {
                    $resp = @{jsonrpc="2.0";id=$msg.id;result=@{}} | ConvertTo-Json -Compress
                    $writer.WriteLine($resp)
                }
                else {
                    Write-Host "`n[UNHANDLED] $($msg.method)" -ForegroundColor Red
                    $resp = @{jsonrpc="2.0";id=$msg.id;error=@{code=-32601;message="Method not found"}} | ConvertTo-Json -Compress
                    $writer.WriteLine($resp)
                }
            }
            elseif ($msg.id -eq 4 -and $msg.result) {
                Write-Host "`n[DONE] stopReason=$($msg.result.stopReason)" -ForegroundColor Green
                break
            }
        }
    } else {
        Start-Sleep -Milliseconds 200
    }
}

$writer.Close()
$reader.Close()
$tcpClient.Close()
Write-Host "`n--- First prompt complete ---"
