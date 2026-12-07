## Context

vordr's internal packages have uneven test coverage. The trivy package (9%) has tests that duplicate source logic instead of testing through the real function. The watcher package (14%) accepts Docker's ~60-method `APIClient` interface, making mocking impractical. The worker pool constructor takes 7 positional parameters. The delta-detection loop in the pool iterates the entire store snapshot to find one image.

All packages are well-structured with clear interfaces — the gaps are testability seams and test coverage, not architectural problems.

## Goals / Non-Goals

**Goals:**
- Raise trivy test coverage from 9% to ~80% by testing real parsing logic
- Raise watcher test coverage from 14% to ~70% with deterministic event-driven tests
- Make worker pool construction self-documenting and extensible
- Eliminate O(n) delta-detection scan with O(1) keyed lookup

**Non-Goals:**
- Changing any external behavior or Docker/Trivy interaction
- Testing `cmd/vordr` entrypoint (acceptable at 0% for Docker binary)
- Testing scanner package beyond existing MeetsThreshold tests (types-only package)
- Adding exec.Command test patterns for Trivy subprocess invocation

## Decisions

### Extract `parseReport()` as standalone function

**Choice:** Extract the JSON parsing loop from `Scan()` into `func parseReport(data []byte) (*ScanResult, error)`.

**Alternative considered:** Use `exec.Command` test helper pattern to mock the Trivy binary. Rejected because: (a) adds OS-specific complexity, (b) the subprocess execution path is trivial — the parsing logic is where bugs hide, (c) `parseReport()` is a pure function that's trivially testable.

### Narrow Docker interface for watcher

**Choice:** Define a 3-method `DockerClient` interface local to the watcher package, satisfied by `*client.Client`.

**Alternative considered:** Use `dockertest` or `testcontainers` for integration testing. Rejected because: (a) requires Docker socket in CI, (b) can't test error paths and edge cases deterministically, (c) the watcher's logic is event routing, not Docker interaction.

The mock uses Go channels (`chan events.Message`, `chan error`) for deterministic event delivery — no timing dependencies.

### PoolConfig struct over positional parameters

**Choice:** Group all 7 `NewPool` parameters into a `PoolConfig` struct.

**Alternative considered:** Keep positional params and add new fields as needed. Rejected because: (a) already at 7 params — Go convention suggests a struct past 3-4, (b) test code benefits from struct literals with named fields, (c) single call site means zero migration cost.

### store.Get(key) for O(1) lookup

**Choice:** Add `func (s *Store) Get(key string) (ScanResult, bool)` using the existing internal map.

**Alternative considered:** Keep the snapshot loop and optimize later. Rejected because: (a) the fix is 5 lines, (b) the store already holds keyed data, (c) the snapshot copy + iteration is wasteful for a single lookup.

## Risks / Trade-offs

- **[Watcher interface may drift from Docker SDK]** → The 3-method interface is narrow and stable. If Docker adds required methods, the compiler catches it at the `*client.Client` satisfaction check.
- **[PoolConfig is a one-way door for the constructor signature]** → Acceptable: single call site, no external consumers, and struct is strictly better for >4 params.
- **[parseReport becomes package-private API surface]** → It's unexported (`parseReport` lowercase) and internal — no stability promise needed.
