package store

import (
	"sync"
	"testing"
	"time"

	"github.com/st0o0/vordr/internal/scanner"
)

func ref(image, tag string) scanner.ImageRef {
	return scanner.ImageRef{Image: image, Tag: tag}
}

func TestAddNewImage(t *testing.T) {
	t.Parallel()
	s := New()
	isNew := s.Add(ref("nginx", "latest"), "web")
	if !isNew {
		t.Fatal("expected isNew=true for first add")
	}

	snap := s.Snapshot()
	if len(snap) != 1 {
		t.Fatalf("expected 1 image, got %d", len(snap))
	}
	if snap[0].Status != scanner.Pending {
		t.Fatalf("expected Pending, got %v", snap[0].Status)
	}
	if len(snap[0].Containers) != 1 || snap[0].Containers[0] != "web" {
		t.Fatalf("expected [web], got %v", snap[0].Containers)
	}
}

func TestAddExistingImage(t *testing.T) {
	t.Parallel()
	s := New()
	s.Add(ref("nginx", "latest"), "web1")
	isNew := s.Add(ref("nginx", "latest"), "web2")
	if isNew {
		t.Fatal("expected isNew=false for duplicate image")
	}

	snap := s.Snapshot()
	if len(snap[0].Containers) != 2 {
		t.Fatalf("expected 2 containers, got %d", len(snap[0].Containers))
	}
}

func TestAddDuplicateContainer(t *testing.T) {
	t.Parallel()
	s := New()
	s.Add(ref("nginx", "latest"), "web")
	s.Add(ref("nginx", "latest"), "web")

	snap := s.Snapshot()
	if len(snap[0].Containers) != 1 {
		t.Fatalf("expected 1 container (deduped), got %d", len(snap[0].Containers))
	}
}

func TestRemoveLastContainer(t *testing.T) {
	t.Parallel()
	s := New()
	s.Add(ref("nginx", "latest"), "web")
	s.Remove("web")

	snap := s.Snapshot()
	if len(snap) != 0 {
		t.Fatalf("expected 0 images after removing last container, got %d", len(snap))
	}
}

func TestRemoveOneOfMultiple(t *testing.T) {
	t.Parallel()
	s := New()
	s.Add(ref("nginx", "latest"), "web1")
	s.Add(ref("nginx", "latest"), "web2")
	s.Remove("web1")

	snap := s.Snapshot()
	if len(snap) != 1 {
		t.Fatalf("expected 1 image, got %d", len(snap))
	}
	if len(snap[0].Containers) != 1 || snap[0].Containers[0] != "web2" {
		t.Fatalf("expected [web2], got %v", snap[0].Containers)
	}
}

func TestSetScanningAndUpdate(t *testing.T) {
	t.Parallel()
	s := New()
	s.Add(ref("nginx", "latest"), "web")

	ok := s.SetScanning("nginx:latest")
	if !ok {
		t.Fatal("expected SetScanning to return true")
	}

	ok = s.SetScanning("nginx:latest")
	if ok {
		t.Fatal("expected SetScanning to return false for already-scanning image")
	}

	counts := map[string]int{"HIGH": 3, "MEDIUM": 12}
	fixable := map[string]int{"HIGH": 2}
	vulns := []scanner.Vulnerability{
		{ID: "CVE-2024-0001", PkgName: "libfoo", InstalledVersion: "1.0", FixedVersion: "1.1", Severity: "HIGH"},
	}
	s.UpdateResult("nginx:latest", counts, fixable, vulns, 14*time.Second)

	snap := s.Snapshot()
	if len(snap[0].Vulnerabilities) != 1 || snap[0].Vulnerabilities[0] != vulns[0] {
		t.Fatalf("unexpected vulnerabilities: %+v", snap[0].Vulnerabilities)
	}
	if snap[0].Status != scanner.Scanned {
		t.Fatalf("expected Scanned, got %v", snap[0].Status)
	}
	if snap[0].Counts["HIGH"] != 3 {
		t.Fatalf("expected HIGH=3, got %d", snap[0].Counts["HIGH"])
	}
	if snap[0].Fixable["HIGH"] != 2 {
		t.Fatalf("expected fixable HIGH=2, got %d", snap[0].Fixable["HIGH"])
	}
	if snap[0].PreviousVulnIDs != nil {
		t.Fatalf("expected nil PreviousVulnIDs after first scan, got %v", snap[0].PreviousVulnIDs)
	}

	vulns2 := []scanner.Vulnerability{
		{ID: "CVE-2024-0002", Severity: "CRITICAL"},
	}
	s.UpdateResult("nginx:latest", counts, fixable, vulns2, time.Second)
	snap = s.Snapshot()
	if len(snap[0].PreviousVulnIDs) != 1 || !snap[0].PreviousVulnIDs["CVE-2024-0001"] {
		t.Fatalf("unexpected PreviousVulnIDs: %v", snap[0].PreviousVulnIDs)
	}
}

func TestSetError(t *testing.T) {
	t.Parallel()
	s := New()
	s.Add(ref("nginx", "latest"), "web")
	s.SetScanning("nginx:latest")
	s.SetError("nginx:latest", "trivy unreachable")

	snap := s.Snapshot()
	if snap[0].Status != scanner.Error {
		t.Fatalf("expected Error, got %v", snap[0].Status)
	}
	if snap[0].Error != "trivy unreachable" {
		t.Fatalf("expected error message, got %q", snap[0].Error)
	}
}

func TestSnapshotIsolation(t *testing.T) {
	t.Parallel()
	s := New()
	s.Add(ref("nginx", "latest"), "web")

	snap := s.Snapshot()
	snap[0].Containers = append(snap[0].Containers, "hacked")

	snap2 := s.Snapshot()
	if len(snap2[0].Containers) != 1 {
		t.Fatal("snapshot mutation leaked into store")
	}
}

func TestImages(t *testing.T) {
	t.Parallel()
	s := New()
	s.Add(ref("nginx", "latest"), "web")
	s.Add(ref("grafana/grafana", "13.3.0"), "grafana")

	images := s.Images()
	if len(images) != 2 {
		t.Fatalf("expected 2 images, got %d", len(images))
	}
}

func TestGetExistingKey(t *testing.T) {
	t.Parallel()
	s := New()
	s.Add(ref("nginx", "latest"), "web")

	state, ok := s.Get("nginx:latest")
	if !ok {
		t.Fatal("expected ok=true for existing key")
	}
	if state.Ref.Image != "nginx" || state.Ref.Tag != "latest" {
		t.Fatalf("expected nginx:latest, got %s:%s", state.Ref.Image, state.Ref.Tag)
	}
	if state.Status != scanner.Pending {
		t.Fatalf("expected Pending, got %v", state.Status)
	}
}

func TestGetMissingKey(t *testing.T) {
	t.Parallel()
	s := New()
	s.Add(ref("nginx", "latest"), "web")

	_, ok := s.Get("redis:7")
	if ok {
		t.Fatal("expected ok=false for missing key")
	}
}

func TestGetEmptyStore(t *testing.T) {
	t.Parallel()
	s := New()

	_, ok := s.Get("nginx:latest")
	if ok {
		t.Fatal("expected ok=false for empty store")
	}
}

func TestGetReturnsPreviousVulnIDs(t *testing.T) {
	t.Parallel()
	s := New()
	s.Add(ref("nginx", "latest"), "web")
	s.SetScanning("nginx:latest")

	vulns := []scanner.Vulnerability{{ID: "CVE-2024-0001", Severity: "HIGH"}}
	s.UpdateResult("nginx:latest", map[string]int{"HIGH": 1}, nil, vulns, time.Second)

	vulns2 := []scanner.Vulnerability{{ID: "CVE-2024-0002", Severity: "CRITICAL"}}
	s.UpdateResult("nginx:latest", map[string]int{"CRITICAL": 1}, nil, vulns2, time.Second)

	state, ok := s.Get("nginx:latest")
	if !ok {
		t.Fatal("expected ok=true")
	}
	if !state.PreviousVulnIDs["CVE-2024-0001"] {
		t.Fatal("expected PreviousVulnIDs to contain CVE-2024-0001")
	}
}

func TestConcurrentAccess(t *testing.T) {
	t.Parallel()
	s := New()
	var wg sync.WaitGroup

	for i := range 100 {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			r := ref("nginx", "latest")
			s.Add(r, "web")
			s.Snapshot()
			if i%2 == 0 {
				s.SetScanning("nginx:latest")
			}
		}(i)
	}

	wg.Wait()
}

func refID(image, tag, id string) scanner.ImageRef {
	return scanner.ImageRef{Image: image, Tag: tag, ImageID: id}
}

// fakeClock lets tests move the store's clock forward.
type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *fakeClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *fakeClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

func newTestStore(retention time.Duration) (*Store, *fakeClock) {
	clock := &fakeClock{t: time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)}
	s := NewWithRetention(retention)
	s.now = clock.now
	return s, clock
}

func scanOnce(t *testing.T, s *Store, key string, vulns []scanner.Vulnerability) {
	t.Helper()
	if !s.SetScanning(key) {
		t.Fatalf("SetScanning(%q) returned false", key)
	}
	s.UpdateResult(key, map[string]int{"HIGH": len(vulns)}, nil, vulns, time.Second)
}

func TestRestartWithSameImageReusesResult(t *testing.T) {
	t.Parallel()
	s, clock := newTestStore(6 * time.Hour)
	r := refID("nginx", "1.25", "sha256:aaa")

	s.Add(r, "web")
	scanOnce(t, s, "nginx:1.25", []scanner.Vulnerability{{ID: "CVE-1", Severity: "HIGH"}})
	scanOnce(t, s, "nginx:1.25", []scanner.Vulnerability{{ID: "CVE-2", Severity: "HIGH"}})

	s.Remove("web")
	clock.advance(time.Minute)

	if s.Add(r, "web") {
		t.Fatal("expected no rescan for a restart with the same image ID")
	}

	snap := s.Snapshot()
	if len(snap) != 1 {
		t.Fatalf("expected 1 image, got %d", len(snap))
	}
	if snap[0].Status != scanner.Scanned {
		t.Fatalf("expected Scanned, got %v", snap[0].Status)
	}
	if len(snap[0].Vulnerabilities) != 1 || snap[0].Vulnerabilities[0].ID != "CVE-2" {
		t.Fatalf("expected the previous result back, got %+v", snap[0].Vulnerabilities)
	}
	if !snap[0].PreviousVulnIDs["CVE-1"] {
		t.Fatalf("expected previous vulnerability IDs to survive, got %v", snap[0].PreviousVulnIDs)
	}
	if len(snap[0].Containers) != 1 || snap[0].Containers[0] != "web" {
		t.Fatalf("expected [web], got %v", snap[0].Containers)
	}
}

func TestOrphanIsHiddenAndNotScanned(t *testing.T) {
	t.Parallel()
	s, _ := newTestStore(6 * time.Hour)
	s.Add(refID("nginx", "1.25", "sha256:aaa"), "web")
	scanOnce(t, s, "nginx:1.25", nil)

	s.Remove("web")

	if got := len(s.Snapshot()); got != 0 {
		t.Fatalf("expected orphan to be hidden from Snapshot, got %d", got)
	}
	if got := len(s.Images()); got != 0 {
		t.Fatalf("expected orphan to be hidden from Images, got %d", got)
	}
	if _, ok := s.Get("nginx:1.25"); ok {
		t.Fatal("expected orphan to be hidden from Get")
	}
	if s.SetScanning("nginx:1.25") {
		t.Fatal("expected SetScanning to return false for an orphan")
	}
}

func TestOrphanThatNeverFinishedIsQueuedAgain(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		prepare func(s *Store)
	}{
		{name: "pending", prepare: func(*Store) {}},
		{name: "error", prepare: func(s *Store) {
			s.SetScanning("nginx:1.25")
			s.SetError("nginx:1.25", "trivy unreachable")
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s, _ := newTestStore(6 * time.Hour)
			r := refID("nginx", "1.25", "sha256:aaa")
			s.Add(r, "web")
			tt.prepare(s)
			s.Remove("web")

			if !s.Add(r, "web") {
				t.Fatal("expected the image to be queued again")
			}
			snap := s.Snapshot()
			if snap[0].Status != scanner.Pending {
				t.Fatalf("expected Pending, got %v", snap[0].Status)
			}
		})
	}
}

func TestOrphanStillScanningIsNotQueuedTwice(t *testing.T) {
	t.Parallel()
	s, _ := newTestStore(6 * time.Hour)
	r := refID("nginx", "1.25", "sha256:aaa")
	s.Add(r, "web")
	s.SetScanning("nginx:1.25")
	s.Remove("web")

	if s.Add(r, "web") {
		t.Fatal("expected no second scan while one is still running")
	}
}

func TestRetentionExpiredTreatsImageAsNew(t *testing.T) {
	t.Parallel()
	s, clock := newTestStore(6 * time.Hour)
	r := refID("nginx", "1.25", "sha256:aaa")
	s.Add(r, "web")
	scanOnce(t, s, "nginx:1.25", []scanner.Vulnerability{{ID: "CVE-1", Severity: "HIGH"}})
	s.Remove("web")

	clock.advance(6 * time.Hour)

	if !s.Add(r, "web") {
		t.Fatal("expected a rescan after the retention expired")
	}
	snap := s.Snapshot()
	if snap[0].Status != scanner.Pending || len(snap[0].Vulnerabilities) != 0 {
		t.Fatalf("expected a fresh pending entry, got %+v", snap[0])
	}
}

func TestExpiredOrphansArePurgedOnContainerEvents(t *testing.T) {
	t.Parallel()
	s, clock := newTestStore(time.Hour)
	s.Add(refID("nginx", "1.25", "sha256:aaa"), "web")
	s.Add(refID("redis", "8", "sha256:bbb"), "cache")
	s.Remove("web")

	clock.advance(30 * time.Minute)
	s.Remove("cache")

	clock.advance(45 * time.Minute) // nginx orphaned 75m, redis 45m
	s.Add(refID("grafana/grafana", "13", "sha256:ccc"), "grafana")

	s.mu.RLock()
	_, nginx := s.images["nginx:1.25"]
	_, redis := s.images["redis:8"]
	s.mu.RUnlock()
	if nginx {
		t.Fatal("expected the expired orphan to be purged")
	}
	if !redis {
		t.Fatal("expected the orphan inside the retention to be kept")
	}
}

func TestResultArrivingForOrphanIsKept(t *testing.T) {
	t.Parallel()
	s, _ := newTestStore(6 * time.Hour)
	r := refID("nginx", "1.25", "sha256:aaa")
	s.Add(r, "web")
	s.SetScanning("nginx:1.25")
	s.Remove("web") // container stops while the scan is running

	s.UpdateResult("nginx:1.25", map[string]int{"HIGH": 1}, nil,
		[]scanner.Vulnerability{{ID: "CVE-1", Severity: "HIGH"}}, time.Second)

	if s.Add(r, "web") {
		t.Fatal("expected the late result to be reused")
	}
	snap := s.Snapshot()
	if snap[0].Status != scanner.Scanned || len(snap[0].Vulnerabilities) != 1 {
		t.Fatalf("expected the late result, got %+v", snap[0])
	}
}

func TestImageIDChangeTriggersRescan(t *testing.T) {
	t.Parallel()
	s, _ := newTestStore(6 * time.Hour)
	s.Add(refID("nginx", "latest", "sha256:aaa"), "web1")
	scanOnce(t, s, "nginx:latest", []scanner.Vulnerability{{ID: "CVE-1", Severity: "HIGH"}})

	if !s.Add(refID("nginx", "latest", "sha256:bbb"), "web2") {
		t.Fatal("expected a rescan when the image ID behind the tag changed")
	}

	images := s.Images()
	if len(images) != 1 || images[0].ImageID != "sha256:bbb" {
		t.Fatalf("expected the new image ID as scan target, got %+v", images)
	}
	snap := s.Snapshot()
	if snap[0].Status != scanner.Pending {
		t.Fatalf("expected Pending, got %v", snap[0].Status)
	}

	// The old CVE set must still be there so the next result can be compared.
	scanOnce(t, s, "nginx:latest", []scanner.Vulnerability{{ID: "CVE-2", Severity: "HIGH"}})
	state, _ := s.Get("nginx:latest")
	if !state.PreviousVulnIDs["CVE-1"] {
		t.Fatalf("expected delta detection to cover the update, got %v", state.PreviousVulnIDs)
	}
}

func hasResult(t *testing.T, s *Store) bool {
	t.Helper()
	snap := s.Snapshot()
	if len(snap) != 1 {
		t.Fatalf("expected one image in the snapshot, got %d", len(snap))
	}
	return snap[0].HasResult
}

func TestHasResultFollowsLastSuccessfulScan(t *testing.T) {
	t.Parallel()
	s, _ := newTestStore(6 * time.Hour)
	key := "nginx:latest"
	s.Add(refID("nginx", "latest", "sha256:aaa"), "web")

	if hasResult(t, s) {
		t.Fatal("a new image must not have a result")
	}
	s.SetScanning(key)
	if hasResult(t, s) {
		t.Fatal("an image in its first scan must not have a result")
	}
	s.SetError(key, "boom")
	if hasResult(t, s) {
		t.Fatal("an image whose first scan failed must not have a result")
	}

	scanOnce(t, s, key, []scanner.Vulnerability{{ID: "CVE-1", Severity: "HIGH"}})
	if !hasResult(t, s) {
		t.Fatal("a scanned image must have a result")
	}
	s.SetScanning(key)
	if !hasResult(t, s) {
		t.Fatal("the result must stay while the image is rescanned")
	}
	s.SetError(key, "boom")
	if !hasResult(t, s) {
		t.Fatal("the result must stay after a failed rescan")
	}
}

func TestHasResultDroppedWhenImageIDChanges(t *testing.T) {
	t.Parallel()
	s, _ := newTestStore(6 * time.Hour)
	key := "nginx:latest"
	s.Add(refID("nginx", "latest", "sha256:aaa"), "web1")
	scanOnce(t, s, key, []scanner.Vulnerability{{ID: "CVE-1", Severity: "HIGH"}})

	s.Add(refID("nginx", "latest", "sha256:bbb"), "web2")
	if hasResult(t, s) {
		t.Fatal("the old result must not count for the new image ID while pending")
	}
	s.SetScanning(key)
	if hasResult(t, s) {
		t.Fatal("the old result must not count while the new image ID is scanned")
	}
	s.SetError(key, "boom")
	if hasResult(t, s) {
		t.Fatal("the old result must not count when the scan of the new image ID failed")
	}

	s.SetScanning(key)
	s.UpdateResult(key, map[string]int{"HIGH": 1}, nil, []scanner.Vulnerability{{ID: "CVE-2", Severity: "HIGH"}}, time.Second)
	if !hasResult(t, s) {
		t.Fatal("the result of the new image ID must count")
	}
}

func TestImageIDChangeOnRestartTriggersRescan(t *testing.T) {
	t.Parallel()
	s, _ := newTestStore(6 * time.Hour)
	s.Add(refID("nginx", "latest", "sha256:aaa"), "web")
	scanOnce(t, s, "nginx:latest", nil)
	s.Remove("web")

	if !s.Add(refID("nginx", "latest", "sha256:bbb"), "web") {
		t.Fatal("expected a rescan when a restart brought a new image ID")
	}
}

func TestUnknownImageIDCountsAsUnchanged(t *testing.T) {
	t.Parallel()
	s, _ := newTestStore(6 * time.Hour)
	s.Add(refID("nginx", "latest", "sha256:aaa"), "web1")
	scanOnce(t, s, "nginx:latest", nil)

	if s.Add(ref("nginx", "latest"), "web2") {
		t.Fatal("expected no rescan when the new image ID is unknown")
	}
	if got := s.Images()[0].ImageID; got != "sha256:aaa" {
		t.Fatalf("expected the known image ID to be kept, got %q", got)
	}

	s2, _ := newTestStore(6 * time.Hour)
	s2.Add(ref("nginx", "latest"), "web1")
	if s2.Add(refID("nginx", "latest", "sha256:aaa"), "web2") {
		t.Fatal("expected no rescan when the stored image ID is unknown")
	}
	if got := s2.Images()[0].ImageID; got != "sha256:aaa" {
		t.Fatalf("expected the image ID to be filled in, got %q", got)
	}
}
