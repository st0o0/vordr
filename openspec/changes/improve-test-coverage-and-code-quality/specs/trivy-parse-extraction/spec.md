## ADDED Requirements

### Requirement: Trivy report parsing is a standalone testable function

The trivy package SHALL expose an unexported `parseReport(data []byte) (*ScanResult, error)` function that converts raw Trivy JSON output into a `ScanResult`. `Scan()` SHALL call `parseReport()` after subprocess execution. Test code SHALL call `parseReport()` directly instead of duplicating parsing logic.

#### Scenario: Valid report with multiple vulnerabilities

- **WHEN** `parseReport` receives valid Trivy JSON containing vulnerabilities with CRITICAL, HIGH, and LOW severities
- **THEN** the returned `ScanResult` SHALL contain all vulnerabilities grouped by image with correct severity counts

#### Scenario: Empty results array

- **WHEN** `parseReport` receives valid Trivy JSON with an empty `Results` array
- **THEN** the returned `ScanResult` SHALL have zero vulnerabilities and no error

#### Scenario: Unknown severity value

- **WHEN** `parseReport` receives a vulnerability with an unrecognized severity string
- **THEN** the severity SHALL default to `UNKNOWN`

#### Scenario: Malformed JSON input

- **WHEN** `parseReport` receives invalid JSON
- **THEN** it SHALL return a non-nil error wrapping the JSON parse failure

#### Scenario: Missing optional fields

- **WHEN** `parseReport` receives valid JSON where vulnerabilities lack optional fields (e.g., `Description`, `FixedVersion`)
- **THEN** the returned vulnerabilities SHALL have zero-value defaults for missing fields without error

### Requirement: Test file does not duplicate source parsing logic

The trivy test file SHALL NOT contain its own JSON deserialization or result-building logic. All parsing tests SHALL exercise the production `parseReport` function.

#### Scenario: Test calls parseReport directly

- **WHEN** a test validates trivy report parsing
- **THEN** it SHALL call `parseReport()` with canned JSON bytes, not re-implement the parsing loop
