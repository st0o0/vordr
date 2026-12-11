## 1. DB age in server mode

- [x] 1.1 Give `DBChecker` the server URL and token settings; remove the `enabled` flag
- [x] 1.2 Implement the server-mode check: HTTP GET `<serverURL>/version`, 10s timeout, decode into `versionOutput`, optional token header
- [x] 1.3 Update `cmd/vordr/main.go` to construct the checker for both modes
- [x] 1.4 Tests with `httptest`: success, non-200, unreachable keeps last value, token header sent
- [x] 1.5 Retry a failed check after one minute with backoff up to the interval (found in 4.3: the server was still downloading its DB at startup and the metric stayed absent for a full interval)

## 2. Retry queue with per-image deadlines

- [x] 2.1 Replace the pending channel with a deadline map and a wake channel
- [x] 2.2 Rewrite `Run` to sleep until the earliest deadline and send all due refs
- [x] 2.3 Tests: many images retried in parallel, shorter backoff overtakes longer one, one pending retry per image, more than 100 pending items

## 3. Store retention and image ID change

- [x] 3.1 Add orphan retention to the store (`NewWithRetention`, lazy purge in `Add`/`Remove`)
- [x] 3.2 Hide orphans from `Snapshot()` and `Images()`; `SetScanning` returns false for them
- [x] 3.3 Re-attach logic in `Add` (same ID reuse, pending/error requeue, expired treated as new)
- [x] 3.4 Image ID change detection in `Add`
- [x] 3.5 Pass the scan interval as retention in `cmd/vordr/main.go`
- [x] 3.6 Tests for every scenario in the `image-state-store` delta spec, plus a watcher test for die followed by start

## 4. Docs and verification

- [x] 4.1 Update README and E2E test plan for server-mode DB age and restart behaviour
- [x] 4.2 `go build ./...`, `go vet ./...`, `go test ./...` pass on Windows; `go test -race ./...` passes in a `golang:1.27` Linux container
- [x] 4.3 Manual check with `docker-compose.dev.yml` in server mode: DB age metric present, per-image retries 30s after their own failure, restart within retention reuses the result, restart after retention rescans
- [x] 4.4 `golangci-lint run ./...` reports 0 issues
