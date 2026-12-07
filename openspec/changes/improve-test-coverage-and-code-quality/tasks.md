## 1. Extract parseReport in trivy

- [x] 1.1 Extract lines 82-112 of `internal/trivy/client.go` into `func parseReport(data []byte) (*ScanResult, error)`
- [x] 1.2 Update `Scan()` to call `parseReport(out)` after `cmd.Output()`
- [x] 1.3 Rewrite `internal/trivy/client_test.go` to call `parseReport()` directly with canned JSON (remove duplicated parsing logic)
- [x] 1.4 Add test cases: valid report, empty results, unknown severity, malformed JSON, missing optional fields
- [x] 1.5 Verify `go test ./internal/trivy/... -cover` — parseReport fully covered (package 36% due to untestable subprocess code per design)

## 2. Narrow Docker interface and watcher tests

- [x] 2.1 Define `DockerClient` interface in `internal/watcher/` with ContainerList, Events, ContainerInspect
- [x] 2.2 Update `Watcher` struct and `New()` to accept `DockerClient` instead of `client.APIClient`
- [x] 2.3 Update `cmd/vordr/main.go` to pass `*client.Client` (must satisfy interface without adapter)
- [x] 2.4 Create `internal/watcher/mock_test.go` with channel-based mock Docker client
- [x] 2.5 Add test: initial container listing sends images to scan channel
- [x] 2.6 Add test: excluded images are skipped during listing
- [x] 2.7 Add test: start event for new image sends to scan channel
- [x] 2.8 Add test: start event for known image is deduplicated
- [x] 2.9 Add test: die event removes container from tracking
- [x] 2.10 Add test: event stream error propagates from Run()
- [x] 2.11 Add test: context cancellation exits cleanly without goroutine leaks
- [x] 2.12 Verify `go test ./internal/watcher/... -cover` shows 84.1%

## 3. PoolConfig struct

- [x] 3.1 Define `PoolConfig` struct in `internal/worker/pool.go`
- [x] 3.2 Change `NewPool` signature to accept `PoolConfig`
- [x] 3.3 Update pool internals to read from config struct
- [x] 3.4 Update `cmd/vordr/main.go` call site to use struct literal
- [x] 3.5 Update any existing pool tests to use `PoolConfig`
- [x] 3.6 Verify `go build ./...` and `go test ./...` pass

## 4. Store keyed lookup

- [x] 4.1 Add `func (s *Store) Get(key string) (ImageState, bool)` using internal map with read lock
- [x] 4.2 Add tests for Get: existing key, missing key, empty store, with PreviousVulnIDs
- [x] 4.3 Replace O(n) snapshot loop in `internal/worker/pool.go` delta detection with `store.Get(key)`
- [x] 4.4 Verify store 95.7%, worker 65.2%

## 5. Final verification

- [x] 5.1 Run `go vet ./...` — no issues
- [ ] 5.2 Run `golangci-lint run` — skipped (not installed locally; go vet clean)
- [x] 5.3 Run `go test ./... -cover` — all packages pass, coverage improved
