## Why

A code quality audit revealed that three internal packages (trivy, watcher, worker) have significant test coverage gaps — trivy at 9%, watcher at 14%, scanner misreported. The trivy test file duplicates parsing logic from the source instead of testing through the real function, meaning parsing changes could pass tests while introducing bugs. Additionally, the worker constructor takes 7 positional parameters, and the pool's delta-detection loop scans the entire store snapshot to find a single image (O(n) instead of O(1)).

## What Changes

- **Extract `parseReport()` in trivy**: Pull the JSON parsing logic (lines 82-112 of `client.go`) into a standalone pure function. `Scan()` calls it; tests call it directly with canned JSON. Eliminates the duplicated parsing logic in `client_test.go`.
- **Narrow Docker interface for watcher**: Define a 3-method `DockerClient` interface (ContainerList, Events, ContainerInspect) instead of accepting Docker's ~60-method `APIClient`. Build a channel-based mock. Add comprehensive watcher tests covering event handling, exclusions, and error paths.
- **Replace `NewPool` 7-param constructor with `PoolConfig` struct**: Self-documenting, extensible, test-friendly. Single call site in `main.go`.
- **Add `store.Get(key)` for O(1) delta detection**: Replace the O(n) snapshot iteration in `pool.go:107-129` with a direct keyed lookup. The store already has keyed internal access.

## Capabilities

### New Capabilities

- `trivy-parse-extraction`: Extract trivy report parsing into a testable pure function and add comprehensive tests
- `watcher-testability`: Define narrow Docker client interface and add watcher event-handling tests
- `pool-config-struct`: Replace positional parameters with config struct for worker pool construction
- `store-keyed-lookup`: Add O(1) keyed access to scan result store for delta detection

### Modified Capabilities

(none — no existing specs)

## Impact

- **internal/trivy**: `client.go` refactored (extract function), `client_test.go` rewritten to use extracted function
- **internal/watcher**: New `DockerClient` interface, `watcher.go` updated to accept interface, new `watcher_test.go`
- **internal/worker**: New `PoolConfig` type, `pool.go` constructor changed, `cmd/vordr/main.go` call site updated
- **internal/store**: New `Get()` method, `pool.go` delta-detection loop simplified, new store tests
- No external API changes, no behavioral changes, no dependency additions
