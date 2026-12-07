package trivy

import (
	"testing"
)

func TestNewCLIStandaloneArgs(t *testing.T) {
	t.Parallel()
	cli := NewCLI("/cache", 5*60000000000, "")
	if cli.serverURL != "" {
		t.Errorf("expected empty serverURL, got %q", cli.serverURL)
	}
	if cli.cacheDir != "/cache" {
		t.Errorf("expected cacheDir /cache, got %q", cli.cacheDir)
	}
}

func TestNewCLIServerArgs(t *testing.T) {
	t.Parallel()
	cli := NewCLI("/cache", 5*60000000000, "http://trivy:4954")
	if cli.serverURL != "http://trivy:4954" {
		t.Errorf("expected serverURL http://trivy:4954, got %q", cli.serverURL)
	}
}

func TestParseReportValid(t *testing.T) {
	t.Parallel()
	raw := []byte(`{
		"SchemaVersion": 2,
		"ArtifactName": "nginx:latest",
		"Results": [{
			"Target": "nginx:latest (debian 12.7)",
			"Vulnerabilities": [
				{"VulnerabilityID": "CVE-2024-0001", "PkgName": "libfoo", "InstalledVersion": "1.0.0", "Severity": "HIGH", "FixedVersion": "1.2.3"},
				{"Severity": "HIGH", "FixedVersion": ""},
				{"Severity": "MEDIUM", "FixedVersion": "2.0.0"},
				{"Severity": "LOW", "FixedVersion": ""},
				{"Severity": "", "FixedVersion": ""}
			]
		}]
	}`)

	result, err := parseReport(raw)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(result.Vulnerabilities) != 5 {
		t.Fatalf("expected 5 vulnerabilities, got %d", len(result.Vulnerabilities))
	}
	if got, want := result.Vulnerabilities[0], (Vulnerability{
		ID: "CVE-2024-0001", PkgName: "libfoo", InstalledVersion: "1.0.0", FixedVersion: "1.2.3", Severity: "HIGH",
	}); got != want {
		t.Fatalf("vuln[0] = %+v, want %+v", got, want)
	}
	if result.Vulnerabilities[4].Severity != "UNKNOWN" {
		t.Fatalf("expected UNKNOWN severity, got %q", result.Vulnerabilities[4].Severity)
	}
	if result.Counts["HIGH"] != 2 {
		t.Fatalf("expected HIGH=2, got %d", result.Counts["HIGH"])
	}
	if result.Counts["MEDIUM"] != 1 {
		t.Fatalf("expected MEDIUM=1, got %d", result.Counts["MEDIUM"])
	}
	if result.Counts["LOW"] != 1 {
		t.Fatalf("expected LOW=1, got %d", result.Counts["LOW"])
	}
	if result.Counts["UNKNOWN"] != 1 {
		t.Fatalf("expected UNKNOWN=1, got %d", result.Counts["UNKNOWN"])
	}
	if result.Fixable["HIGH"] != 1 {
		t.Fatalf("expected fixable HIGH=1, got %d", result.Fixable["HIGH"])
	}
	if result.Fixable["MEDIUM"] != 1 {
		t.Fatalf("expected fixable MEDIUM=1, got %d", result.Fixable["MEDIUM"])
	}
}

func TestParseReportEmptyResults(t *testing.T) {
	t.Parallel()
	raw := []byte(`{"SchemaVersion": 2, "Results": [{"Vulnerabilities": null}]}`)

	result, err := parseReport(raw)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(result.Vulnerabilities) != 0 {
		t.Fatalf("expected 0 vulnerabilities, got %d", len(result.Vulnerabilities))
	}
	if len(result.Counts) != 0 {
		t.Fatalf("expected empty counts, got %v", result.Counts)
	}
}

func TestParseReportMultipleResults(t *testing.T) {
	t.Parallel()
	raw := []byte(`{
		"SchemaVersion": 2,
		"Results": [
			{"Vulnerabilities": [{"Severity": "CRITICAL", "FixedVersion": "1.0"}]},
			{"Vulnerabilities": [{"Severity": "CRITICAL", "FixedVersion": ""}, {"Severity": "LOW", "FixedVersion": ""}]}
		]
	}`)

	result, err := parseReport(raw)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if result.Counts["CRITICAL"] != 2 {
		t.Fatalf("expected CRITICAL=2, got %d", result.Counts["CRITICAL"])
	}
	if result.Fixable["CRITICAL"] != 1 {
		t.Fatalf("expected fixable CRITICAL=1, got %d", result.Fixable["CRITICAL"])
	}
	if len(result.Vulnerabilities) != 3 {
		t.Fatalf("expected 3 vulnerabilities, got %d", len(result.Vulnerabilities))
	}
}

func TestParseReportUnknownSeverity(t *testing.T) {
	t.Parallel()
	raw := []byte(`{
		"Results": [{
			"Vulnerabilities": [
				{"VulnerabilityID": "CVE-2024-9999", "Severity": "SUPERCRITICAL"}
			]
		}]
	}`)

	result, err := parseReport(raw)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if result.Counts["SUPERCRITICAL"] != 1 {
		t.Fatalf("expected SUPERCRITICAL=1, got %d", result.Counts["SUPERCRITICAL"])
	}
	if result.Vulnerabilities[0].Severity != "SUPERCRITICAL" {
		t.Fatalf("expected SUPERCRITICAL, got %q", result.Vulnerabilities[0].Severity)
	}
}

func TestParseReportMalformedJSON(t *testing.T) {
	t.Parallel()
	raw := []byte(`{not valid json`)

	_, err := parseReport(raw)
	if err == nil {
		t.Fatal("expected error for malformed JSON")
	}
}

func TestParseReportMissingOptionalFields(t *testing.T) {
	t.Parallel()
	raw := []byte(`{
		"Results": [{
			"Vulnerabilities": [
				{"VulnerabilityID": "CVE-2024-0001", "Severity": "HIGH"}
			]
		}]
	}`)

	result, err := parseReport(raw)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	v := result.Vulnerabilities[0]
	if v.PkgName != "" {
		t.Fatalf("expected empty PkgName, got %q", v.PkgName)
	}
	if v.InstalledVersion != "" {
		t.Fatalf("expected empty InstalledVersion, got %q", v.InstalledVersion)
	}
	if v.FixedVersion != "" {
		t.Fatalf("expected empty FixedVersion, got %q", v.FixedVersion)
	}
}

func TestParseReportEmptySeverityBecomesUnknown(t *testing.T) {
	t.Parallel()
	raw := []byte(`{
		"Results": [{
			"Vulnerabilities": [{"VulnerabilityID": "CVE-2024-0001", "Severity": ""}]
		}]
	}`)

	result, err := parseReport(raw)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if result.Vulnerabilities[0].Severity != "UNKNOWN" {
		t.Fatalf("expected UNKNOWN, got %q", result.Vulnerabilities[0].Severity)
	}
	if result.Counts["UNKNOWN"] != 1 {
		t.Fatalf("expected UNKNOWN=1, got %d", result.Counts["UNKNOWN"])
	}
}

func TestParseReportEmptyResultsArray(t *testing.T) {
	t.Parallel()
	raw := []byte(`{"Results": []}`)

	result, err := parseReport(raw)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(result.Vulnerabilities) != 0 {
		t.Fatalf("expected 0 vulnerabilities, got %d", len(result.Vulnerabilities))
	}
}
