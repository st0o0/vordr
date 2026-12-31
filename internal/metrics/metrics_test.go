package metrics

import (
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"

	"github.com/st0o0/vordr/internal/scanner"
)

type mockStore struct {
	states []scanner.ImageState
}

func (m *mockStore) Snapshot() []scanner.ImageState {
	return m.states
}

func newTestCollector(store Snapshotter, vulnInfo bool) *Collector {
	var active atomic.Int64
	return NewCollector(store, &active, func() int { return 0 }, func() time.Time { return time.Time{} }, vulnInfo)
}

func TestCollectorEmptyStore(t *testing.T) {
	t.Parallel()
	c := newTestCollector(&mockStore{}, false)

	registry := prometheus.NewRegistry()
	registry.MustRegister(c)

	count, err := testutil.GatherAndCount(registry)
	if err != nil {
		t.Fatal(err)
	}
	if count != 6 {
		t.Fatalf("expected 6 metrics (operational), got %d", count)
	}
}

func TestCollectorWithScannedImage(t *testing.T) {
	t.Parallel()
	store := &mockStore{
		states: []scanner.ImageState{
			{
				Ref:        scanner.ImageRef{Image: "nginx", Tag: "latest"},
				Status:     scanner.Scanned,
				HasResult:  true,
				Containers: []string{"web"},
				Counts:     map[string]int{"HIGH": 3, "MEDIUM": 12},
				Fixable:    map[string]int{"HIGH": 2},
				ScannedAt:  time.Unix(1730000000, 0),
				Duration:   14200 * time.Millisecond,
			},
		},
	}

	var active atomic.Int64
	active.Store(1)
	c := NewCollector(store, &active, func() int { return 2 }, func() time.Time { return time.Unix(1730000000, 0) }, false)

	registry := prometheus.NewRegistry()
	registry.MustRegister(c)

	expected := `
# HELP vordr_scan_workers_active Currently active scan workers
# TYPE vordr_scan_workers_active gauge
vordr_scan_workers_active 1
`
	if err := testutil.CollectAndCompare(c, strings.NewReader(expected), "vordr_scan_workers_active"); err != nil {
		t.Fatal(err)
	}

	expected = `
# HELP vordr_images_scanned Images successfully scanned
# TYPE vordr_images_scanned gauge
vordr_images_scanned 1
`
	if err := testutil.CollectAndCompare(c, strings.NewReader(expected), "vordr_images_scanned"); err != nil {
		t.Fatal(err)
	}

	expected = `
# HELP vordr_vulnerability_count Vulnerability count by severity
# TYPE vordr_vulnerability_count gauge
vordr_vulnerability_count{image="nginx",severity="HIGH",tag="latest"} 3
vordr_vulnerability_count{image="nginx",severity="MEDIUM",tag="latest"} 12
`
	if err := testutil.CollectAndCompare(c, strings.NewReader(expected), "vordr_vulnerability_count"); err != nil {
		t.Fatal(err)
	}
}

func TestCollectorPendingImageNoVulnMetrics(t *testing.T) {
	t.Parallel()
	store := &mockStore{
		states: []scanner.ImageState{
			{
				Ref:        scanner.ImageRef{Image: "nginx", Tag: "latest"},
				Status:     scanner.Pending,
				Containers: []string{"web"},
			},
		},
	}

	c := newTestCollector(store, false)

	registry := prometheus.NewRegistry()
	registry.MustRegister(c)

	metrics, err := testutil.GatherAndCount(registry, "vordr_vulnerability_count")
	if err != nil {
		t.Fatal(err)
	}
	if metrics != 0 {
		t.Fatalf("expected 0 vulnerability metrics for pending image, got %d", metrics)
	}
}

// resultMetrics are the per-image series that depend on a scan result.
var resultMetrics = []string{
	"vordr_vulnerability_count",
	"vordr_fixable_count",
	"vordr_scan_timestamp_seconds",
	"vordr_scan_duration_seconds",
	"vordr_vulnerability_info",
}

// TestCollectorEmitsResultsByState covers the state table in the design: the
// last result is emitted exactly when the store reports one, whatever the
// scan state is.
func TestCollectorEmitsResultsByState(t *testing.T) {
	t.Parallel()
	scannedAt := time.Unix(1730000000, 0)
	tests := []struct {
		name      string
		status    scanner.Status
		hasResult bool
		scannedAt time.Time
	}{
		{"pending new image", scanner.Pending, false, time.Time{}},
		{"pending after image ID change", scanner.Pending, false, scannedAt},
		{"first scan running", scanner.Scanning, false, time.Time{}},
		{"scan of a new image ID running", scanner.Scanning, false, scannedAt},
		{"rescan running", scanner.Scanning, true, scannedAt},
		{"scanned", scanner.Scanned, true, scannedAt},
		{"first scan failed", scanner.Error, false, time.Time{}},
		{"rescan failed", scanner.Error, true, scannedAt},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			store := &mockStore{states: []scanner.ImageState{{
				Ref:        scanner.ImageRef{Image: "nginx", Tag: "latest"},
				Status:     tt.status,
				HasResult:  tt.hasResult,
				Containers: []string{"web"},
				Counts:     map[string]int{"HIGH": 1},
				Fixable:    map[string]int{"HIGH": 1},
				ScannedAt:  tt.scannedAt,
				Duration:   2 * time.Second,
				Vulnerabilities: []scanner.Vulnerability{
					{ID: "CVE-1", PkgName: "openssl", InstalledVersion: "3.0.1", FixedVersion: "3.0.9", Severity: "HIGH"},
				},
			}}}
			registry := prometheus.NewRegistry()
			registry.MustRegister(newTestCollector(store, true))

			want := 0
			if tt.hasResult {
				want = 1
			}
			for _, name := range resultMetrics {
				got, err := testutil.GatherAndCount(registry, name)
				if err != nil {
					t.Fatal(err)
				}
				if got != want {
					t.Errorf("%s: got %d series, want %d", name, got, want)
				}
			}

			// The scan state itself is always reported.
			if got, err := testutil.GatherAndCount(registry, "vordr_image_scan_status"); err != nil || got != 1 {
				t.Errorf("vordr_image_scan_status: got %d series (err %v), want 1", got, err)
			}
		})
	}
}

func TestCollectorKeepsScanTimestampOfLastSuccess(t *testing.T) {
	t.Parallel()
	store := &mockStore{states: []scanner.ImageState{{
		Ref:       scanner.ImageRef{Image: "nginx", Tag: "latest"},
		Status:    scanner.Error,
		HasResult: true,
		ScannedAt: time.Unix(1730000000, 0),
		Duration:  14200 * time.Millisecond,
	}}}
	c := newTestCollector(store, false)

	expected := `
# HELP vordr_image_scan_status Image scan state (0=pending, 1=scanning, 2=scanned, 3=error)
# TYPE vordr_image_scan_status gauge
vordr_image_scan_status{image="nginx",tag="latest"} 3
# HELP vordr_scan_duration_seconds Duration of last scan in seconds
# TYPE vordr_scan_duration_seconds gauge
vordr_scan_duration_seconds{image="nginx",tag="latest"} 14.2
# HELP vordr_scan_timestamp_seconds Unix timestamp of last scan
# TYPE vordr_scan_timestamp_seconds gauge
vordr_scan_timestamp_seconds{image="nginx",tag="latest"} 1.73e+09
`
	if err := testutil.CollectAndCompare(c, strings.NewReader(expected),
		"vordr_image_scan_status", "vordr_scan_duration_seconds", "vordr_scan_timestamp_seconds"); err != nil {
		t.Fatal(err)
	}
}

func vulnInfoStore(vulns ...scanner.Vulnerability) *mockStore {
	counts := map[string]int{}
	fixable := map[string]int{}
	for _, v := range vulns {
		counts[v.Severity]++
		if v.FixedVersion != "" {
			fixable[v.Severity]++
		}
	}
	return &mockStore{states: []scanner.ImageState{{
		Ref:             scanner.ImageRef{Image: "grafana/grafana", Tag: "13.3.0"},
		Status:          scanner.Scanned,
		HasResult:       true,
		Containers:      []string{"grafana"},
		Counts:          counts,
		Fixable:         fixable,
		ScannedAt:       time.Unix(1730000000, 0),
		Duration:        time.Second,
		Vulnerabilities: vulns,
	}}}
}

func TestCollectorVulnInfo(t *testing.T) {
	t.Parallel()
	store := vulnInfoStore(
		scanner.Vulnerability{ID: "CVE-2026-1234", PkgName: "openssl", InstalledVersion: "3.0.1", FixedVersion: "3.0.9", Severity: "HIGH"},
		scanner.Vulnerability{ID: "CVE-2026-2222", PkgName: "zlib", InstalledVersion: "1.3", Severity: "CRITICAL"},
		scanner.Vulnerability{ID: "GHSA-aaaa-bbbb-cccc", PkgName: "lodash", InstalledVersion: "4.17.20", FixedVersion: "4.17.21", Severity: "MEDIUM"},
		scanner.Vulnerability{ID: "CVE-2026-3333", PkgName: "busybox", InstalledVersion: "1.36.1", Severity: "LOW"},
		scanner.Vulnerability{ID: "CVE-2026-4444", PkgName: "libfoo", InstalledVersion: "0.1", Severity: "UNKNOWN"},
	)
	c := newTestCollector(store, true)

	expected := `
# HELP vordr_vulnerability_info One series per distinct finding of an image (value 1)
# TYPE vordr_vulnerability_info gauge
vordr_vulnerability_info{fixed_version="",image="grafana/grafana",installed_version="0.1",package="libfoo",severity="UNKNOWN",tag="13.3.0",vuln_id="CVE-2026-4444"} 1
vordr_vulnerability_info{fixed_version="",image="grafana/grafana",installed_version="1.3",package="zlib",severity="CRITICAL",tag="13.3.0",vuln_id="CVE-2026-2222"} 1
vordr_vulnerability_info{fixed_version="",image="grafana/grafana",installed_version="1.36.1",package="busybox",severity="LOW",tag="13.3.0",vuln_id="CVE-2026-3333"} 1
vordr_vulnerability_info{fixed_version="3.0.9",image="grafana/grafana",installed_version="3.0.1",package="openssl",severity="HIGH",tag="13.3.0",vuln_id="CVE-2026-1234"} 1
vordr_vulnerability_info{fixed_version="4.17.21",image="grafana/grafana",installed_version="4.17.20",package="lodash",severity="MEDIUM",tag="13.3.0",vuln_id="GHSA-aaaa-bbbb-cccc"} 1
`
	if err := testutil.CollectAndCompare(c, strings.NewReader(expected), "vordr_vulnerability_info"); err != nil {
		t.Fatal(err)
	}
}

func TestCollectorVulnInfoDeduplicates(t *testing.T) {
	t.Parallel()
	stdlib := scanner.Vulnerability{ID: "CVE-2026-5555", PkgName: "stdlib", InstalledVersion: "1.26.1", FixedVersion: "1.26.2", Severity: "HIGH"}
	other := stdlib
	other.InstalledVersion = "1.27.0"
	// Three binaries report the same finding, a fourth one is built with a
	// different Go version.
	store := vulnInfoStore(stdlib, stdlib, stdlib, other)

	registry := prometheus.NewRegistry()
	registry.MustRegister(newTestCollector(store, true))

	// A duplicate label set would make the gather fail.
	got, err := testutil.GatherAndCount(registry, "vordr_vulnerability_info")
	if err != nil {
		t.Fatalf("gather failed: %v", err)
	}
	if got != 2 {
		t.Fatalf("got %d info series, want 2 (one per installed version)", got)
	}

	// The counts keep every reported finding.
	expected := `
# HELP vordr_vulnerability_count Vulnerability count by severity
# TYPE vordr_vulnerability_count gauge
vordr_vulnerability_count{image="grafana/grafana",severity="HIGH",tag="13.3.0"} 4
`
	if err := testutil.GatherAndCompare(registry, strings.NewReader(expected), "vordr_vulnerability_count"); err != nil {
		t.Fatal(err)
	}
}

func TestCollectorVulnInfoDisabled(t *testing.T) {
	t.Parallel()
	vuln := scanner.Vulnerability{ID: "CVE-2026-1234", PkgName: "openssl", InstalledVersion: "3.0.1", FixedVersion: "3.0.9", Severity: "HIGH"}

	gather := func(vulnInfo bool) map[string]int {
		t.Helper()
		registry := prometheus.NewRegistry()
		registry.MustRegister(newTestCollector(vulnInfoStore(vuln), vulnInfo))
		families, err := registry.Gather()
		if err != nil {
			t.Fatal(err)
		}
		out := make(map[string]int, len(families))
		for _, f := range families {
			out[f.GetName()] = len(f.GetMetric())
		}
		return out
	}

	off := gather(false)
	if n, ok := off["vordr_vulnerability_info"]; ok {
		t.Fatalf("info metric emitted while disabled (%d series)", n)
	}

	on := gather(true)
	if on["vordr_vulnerability_info"] != 1 {
		t.Fatalf("got %d info series while enabled, want 1", on["vordr_vulnerability_info"])
	}
	delete(on, "vordr_vulnerability_info")
	if len(on) != len(off) {
		t.Fatalf("other metric families differ: on=%v off=%v", on, off)
	}
	for name, n := range off {
		if on[name] != n {
			t.Errorf("%s: %d series while disabled, %d while enabled", name, n, on[name])
		}
	}
}
