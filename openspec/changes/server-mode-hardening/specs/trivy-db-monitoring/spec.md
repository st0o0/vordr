## MODIFIED Requirements

### Requirement: Periodic DB version check
A background goroutine SHALL check the Trivy vulnerability DB version periodically (every 30 minutes) and extract the VulnerabilityDB.UpdatedAt timestamp. In standalone mode it SHALL run `trivy version --format json`. In server mode it SHALL send an HTTP GET to `<VORDR_TRIVY_SERVER_URL>/version`.

#### Scenario: Periodic check
- **WHEN** 30 minutes elapse
- **THEN** the DB check SHALL execute and update the stored timestamp

#### Scenario: Startup check
- **WHEN** vordr starts
- **THEN** the DB check SHALL execute once immediately

### Requirement: DB freshness monitoring
The DBChecker SHALL be active in both modes and emit `vordr_trivy_db_updated_timestamp_seconds`. In standalone mode it SHALL report the local DB. In server mode it SHALL report the DB of the Trivy server that answers the scans.

#### Scenario: Standalone mode - local DB
- **WHEN** vordr runs in standalone mode
- **THEN** DBChecker periodically runs `trivy version --format json` and emits the DB timestamp metric

#### Scenario: Server mode - server DB
- **WHEN** vordr runs in server mode and the server answers `GET /version` with a VulnerabilityDB.UpdatedAt value
- **THEN** `vordr_trivy_db_updated_timestamp_seconds` SHALL be emitted with that timestamp

#### Scenario: Server mode - server unreachable
- **WHEN** the request to `/version` fails or returns a non-200 status
- **THEN** the metric SHALL retain its last known value and the failure SHALL be logged
- **AND** the metric SHALL be absent if no check has succeeded yet

#### Scenario: Server mode - token configured
- **WHEN** `TRIVY_TOKEN` is set in the environment
- **THEN** the `/version` request SHALL carry the token in the header named by `TRIVY_TOKEN_HEADER` (default `Trivy-Token`)

## ADDED Requirements

### Requirement: Early retry after a failed DB check
After a failed DB check the next check SHALL run after one minute instead of the regular interval. The wait SHALL double with every further failure, capped at the regular interval, and SHALL return to the regular interval after a successful check.

#### Scenario: Server not ready at startup
- **WHEN** the startup check fails because the Trivy server is still downloading its DB
- **THEN** the check SHALL be repeated after one minute
- **AND** `vordr_trivy_db_updated_timestamp_seconds` SHALL appear once a check succeeds

#### Scenario: Permanently failing check
- **WHEN** every check fails
- **THEN** the wait between checks SHALL grow to the regular interval and stay there
