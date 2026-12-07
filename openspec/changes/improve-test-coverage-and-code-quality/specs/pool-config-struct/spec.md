## ADDED Requirements

### Requirement: Worker pool accepts a configuration struct

`NewPool` SHALL accept a single `PoolConfig` struct parameter instead of 7 positional parameters. The struct SHALL contain fields for: Workers, ScanCh, Store, Scanner, AlertSeverity, RetryQueue, and Logger.

#### Scenario: Pool construction with config struct

- **WHEN** `NewPool` is called with a `PoolConfig` struct
- **THEN** the pool SHALL be constructed with the same behavior as the previous positional-parameter constructor

#### Scenario: Call site in main.go uses struct literal

- **WHEN** `cmd/vordr/main.go` constructs a pool
- **THEN** it SHALL use a `PoolConfig` struct literal with named fields
