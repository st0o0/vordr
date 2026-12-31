## Purpose

Grafana dashboard definition shipped with the repository for visualizing vordr metrics.

## Requirements

### Requirement: Grafana dashboard JSON definition
The project SHALL include a Grafana dashboard JSON file at grafana/vordr-dashboard.json that visualizes vordr metrics.

#### Scenario: Dashboard import
- **WHEN** the JSON file is imported into Grafana
- **THEN** it SHALL create a working dashboard with panels for CVE overview, severity distribution, scan status, and DB age

#### Scenario: Dashboard panels
- **WHEN** viewing the dashboard with vordr metrics available
- **THEN** it SHALL show: stat panels (total/scanned/pending/errors), severity bar chart, per-image table, DB age gauge, and scan duration history

### Requirement: CVE search row
The dashboard at grafana/vordr-dashboard.json SHALL contain a row for searching individual findings, built on `vordr_vulnerability_info`. It SHALL provide text variables for vulnerability ID and package, a severity variable, and a way to show fixable findings only. The search SHALL match substrings without regard to case, and SHALL treat characters typed by the user as literal text, not as regular expression syntax.

#### Scenario: Search by vulnerability ID
- **WHEN** the user enters `CVE-2026-1234` in the vulnerability ID variable
- **THEN** the result table SHALL list every image and tag that has this finding, with package, installed version, fixed version, and severity
- **AND** stat panels SHALL show the number of matching findings and the number of affected images

#### Scenario: Search by package
- **WHEN** the user enters `openssl` in the package variable and leaves the vulnerability ID empty
- **THEN** the result table SHALL list all findings in packages whose name contains `openssl`

#### Scenario: Fixable only
- **WHEN** the user restricts the search to fixable findings
- **THEN** the result table SHALL list only findings with a non-empty fixed version

#### Scenario: Empty search stays bounded
- **WHEN** both text variables are empty and the dashboard is opened with its defaults
- **THEN** the result table SHALL be limited by the default severity selection instead of listing every finding

#### Scenario: Info metric disabled
- **WHEN** the scraped vordr instances run without `VORDR_VULN_INFO_METRICS`
- **THEN** the search row SHALL show no data
- **AND** every other row of the dashboard SHALL work unchanged
