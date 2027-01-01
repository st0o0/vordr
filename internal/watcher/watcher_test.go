package watcher

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/events"
	"github.com/moby/moby/client"

	"github.com/st0o0/vordr/internal/scanner"
	"github.com/st0o0/vordr/internal/store"
)

func TestParseImageRef(t *testing.T) {
	t.Parallel()
	tests := []struct {
		input string
		want  scanner.ImageRef
	}{
		{"grafana/grafana:13.3.0", scanner.ImageRef{Image: "grafana/grafana", Tag: "13.3.0"}},
		{"nginx", scanner.ImageRef{Image: "nginx", Tag: "latest"}},
		{"nginx:1.25", scanner.ImageRef{Image: "nginx", Tag: "1.25"}},
		{"ghcr.io/st0o0/vordr:1.0.0", scanner.ImageRef{Image: "ghcr.io/st0o0/vordr", Tag: "1.0.0"}},
		{"localhost:5000/myapp:dev", scanner.ImageRef{Image: "localhost:5000/myapp", Tag: "dev"}},
		{"registry.example.com:5000/org/app:v2", scanner.ImageRef{Image: "registry.example.com:5000/org/app", Tag: "v2"}},
		{"ubuntu", scanner.ImageRef{Image: "ubuntu", Tag: "latest"}},
		{"ghcr.io/org/app:rolling@sha256:52d09607f72d475ba75cfc781f9041cf679ddb16ed2e9dfb8a2139cc1e89ab94", scanner.ImageRef{Image: "ghcr.io/org/app", Tag: "rolling"}},
		{"nginx@sha256:abc123def456", scanner.ImageRef{Image: "nginx", Tag: "latest"}},
		{"ghcr.io/org/app:v2.1@sha256:deadbeef", scanner.ImageRef{Image: "ghcr.io/org/app", Tag: "v2.1"}},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			got := ParseImageRef(tt.input)
			if got != tt.want {
				t.Errorf("ParseImageRef(%q) = %v, want %v", tt.input, got, tt.want)
			}
		})
	}
}

func TestInitialListingSendsImages(t *testing.T) {
	t.Parallel()
	mock := newMockDocker()
	mock.containers = []container.Summary{
		{Image: "nginx:1.25", ImageID: "sha256:aaa111", Names: []string{"/web"}},
		{Image: "grafana/grafana:13.3.0", ImageID: "sha256:bbb222", Names: []string{"/grafana"}},
		{Image: "redis:7", ImageID: "sha256:ccc333", Names: []string{"/cache"}},
	}

	st := store.New()
	scanCh := make(chan scanner.ImageRef, 10)

	w := New(mock, st, scanCh, 0, neverExclude, discardLogger())

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	go func() {
		time.Sleep(200 * time.Millisecond)
		cancel()
	}()

	_ = w.Run(ctx)

	close(scanCh)
	var refs []scanner.ImageRef
	for r := range scanCh {
		refs = append(refs, r)
	}

	if len(refs) != 3 {
		t.Fatalf("expected 3 images sent to scanCh, got %d", len(refs))
	}
}

func TestExcludedImagesSkipped(t *testing.T) {
	t.Parallel()
	mock := newMockDocker()
	mock.containers = []container.Summary{
		{Image: "nginx:1.25", ImageID: "sha256:aaa111", Names: []string{"/web"}},
		{Image: "grafana/grafana:13.3.0", ImageID: "sha256:bbb222", Names: []string{"/grafana"}},
	}

	st := store.New()
	scanCh := make(chan scanner.ImageRef, 10)

	exclude := func(image string) bool { return image == "grafana/grafana:13.3.0" }
	w := New(mock, st, scanCh, 0, exclude, discardLogger())

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	go func() {
		time.Sleep(200 * time.Millisecond)
		cancel()
	}()

	_ = w.Run(ctx)

	close(scanCh)
	var refs []scanner.ImageRef
	for r := range scanCh {
		refs = append(refs, r)
	}

	if len(refs) != 1 {
		t.Fatalf("expected 1 image (excluded grafana), got %d", len(refs))
	}
	if refs[0].Image != "nginx" {
		t.Fatalf("expected nginx, got %s", refs[0].Image)
	}
}

func TestStartEventNewImage(t *testing.T) {
	t.Parallel()
	mock := newMockDocker()
	st := store.New()
	scanCh := make(chan scanner.ImageRef, 10)

	w := New(mock, st, scanCh, 0, neverExclude, discardLogger())

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	go func() {
		mock.messages <- events.Message{
			Action: events.ActionStart,
			Actor: events.Actor{
				ID:         "container123abc",
				Attributes: map[string]string{"name": "web", "image": "nginx:1.25"},
			},
		}
		time.Sleep(100 * time.Millisecond)
		cancel()
	}()

	_ = w.Run(ctx)

	close(scanCh)
	var refs []scanner.ImageRef
	for r := range scanCh {
		refs = append(refs, r)
	}

	if len(refs) != 1 {
		t.Fatalf("expected 1 image from start event, got %d", len(refs))
	}
	if refs[0].Image != "nginx" || refs[0].Tag != "1.25" {
		t.Fatalf("expected nginx:1.25, got %s:%s", refs[0].Image, refs[0].Tag)
	}
}

func TestStartEventKnownImageDeduplicated(t *testing.T) {
	t.Parallel()
	mock := newMockDocker()
	mock.containers = []container.Summary{
		{Image: "nginx:1.25", ImageID: "sha256:aaa111", Names: []string{"/web1"}},
	}

	st := store.New()
	scanCh := make(chan scanner.ImageRef, 10)

	w := New(mock, st, scanCh, 0, neverExclude, discardLogger())

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	go func() {
		time.Sleep(100 * time.Millisecond)
		mock.messages <- events.Message{
			Action: events.ActionStart,
			Actor: events.Actor{
				ID:         "container456def",
				Attributes: map[string]string{"name": "web2", "image": "nginx:1.25"},
			},
		}
		time.Sleep(100 * time.Millisecond)
		cancel()
	}()

	_ = w.Run(ctx)

	close(scanCh)
	var refs []scanner.ImageRef
	for r := range scanCh {
		refs = append(refs, r)
	}

	if len(refs) != 1 {
		t.Fatalf("expected 1 image (deduplicated), got %d", len(refs))
	}
}

func TestDieEventRemovesContainer(t *testing.T) {
	t.Parallel()
	mock := newMockDocker()
	mock.containers = []container.Summary{
		{Image: "nginx:1.25", ImageID: "sha256:aaa111", Names: []string{"/web"}},
	}

	st := store.New()
	scanCh := make(chan scanner.ImageRef, 10)

	w := New(mock, st, scanCh, 0, neverExclude, discardLogger())

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	go func() {
		time.Sleep(100 * time.Millisecond)
		mock.messages <- events.Message{
			Action: events.ActionDie,
			Actor: events.Actor{
				ID:         "container123abc",
				Attributes: map[string]string{"name": "web", "image": "nginx:1.25"},
			},
		}
		time.Sleep(100 * time.Millisecond)
		cancel()
	}()

	_ = w.Run(ctx)

	snap := st.Snapshot()
	if len(snap) != 0 {
		t.Fatalf("expected 0 images after die event, got %d", len(snap))
	}
}

func TestEventStreamErrorPropagates(t *testing.T) {
	t.Parallel()
	mock := newMockDocker()
	st := store.New()
	scanCh := make(chan scanner.ImageRef, 10)

	w := New(mock, st, scanCh, 0, neverExclude, discardLogger())

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	expectedErr := fmt.Errorf("connection lost")

	go func() {
		mock.errCh <- expectedErr
	}()

	err := w.Run(ctx)
	if err == nil {
		t.Fatal("expected error from event stream")
	}
	if err.Error() != expectedErr.Error() {
		t.Fatalf("expected %q, got %q", expectedErr, err)
	}
}

func TestContextCancellationExitsCleanly(t *testing.T) {
	t.Parallel()
	mock := newMockDocker()
	st := store.New()
	scanCh := make(chan scanner.ImageRef, 10)

	w := New(mock, st, scanCh, 0, neverExclude, discardLogger())

	ctx, cancel := context.WithCancel(context.Background())

	done := make(chan error, 1)
	go func() {
		done <- w.Run(ctx)
	}()

	cancel()

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("expected nil error on cancellation, got %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Run did not exit after context cancellation")
	}
}

func TestRestartEventsRescanOnlyWhenImageChanged(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name         string
		restartedID  string
		wantScans    int
		wantScanned  scanner.Status
		wantTargetID string
	}{
		{name: "same image", restartedID: "sha256:aaa111", wantScans: 1, wantScanned: scanner.Scanned, wantTargetID: "sha256:aaa111"},
		{name: "new image behind the tag", restartedID: "sha256:bbb222", wantScans: 2, wantScanned: scanner.Pending, wantTargetID: "sha256:bbb222"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			mock := newMockDocker()
			mock.containers = []container.Summary{
				{Image: "nginx:1.25", ImageID: "sha256:aaa111", Names: []string{"/web"}},
			}
			mock.inspectFn = func(string) (client.ContainerInspectResult, error) {
				return client.ContainerInspectResult{Container: container.InspectResponse{Image: tt.restartedID}}, nil
			}

			st := store.New()
			scanCh := make(chan scanner.ImageRef, 10)
			w := New(mock, st, scanCh, 0, neverExclude, discardLogger())

			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()

			go func() {
				// Let the initial scan finish before the container restarts.
				<-scanCh
				st.SetScanning("nginx:1.25")
				st.UpdateResult("nginx:1.25", map[string]int{"HIGH": 1}, nil,
					[]scanner.Vulnerability{{ID: "CVE-1", Severity: "HIGH"}}, time.Second)

				attrs := map[string]string{"name": "web", "image": "nginx:1.25"}
				mock.messages <- events.Message{Action: events.ActionDie, Actor: events.Actor{ID: "c1", Attributes: attrs}}
				mock.messages <- events.Message{Action: events.ActionStart, Actor: events.Actor{ID: "c1", Attributes: attrs}}
				time.Sleep(200 * time.Millisecond)
				cancel()
			}()

			_ = w.Run(ctx)

			scans := 1 + len(scanCh) // the initial scan was consumed above
			if scans != tt.wantScans {
				t.Fatalf("expected %d scans, got %d", tt.wantScans, scans)
			}

			snap := st.Snapshot()
			if len(snap) != 1 {
				t.Fatalf("expected the image to be tracked again, got %d images", len(snap))
			}
			if snap[0].Status != tt.wantScanned {
				t.Fatalf("expected status %v, got %v", tt.wantScanned, snap[0].Status)
			}
			if snap[0].Ref.ImageID != tt.wantTargetID {
				t.Fatalf("expected scan target %q, got %q", tt.wantTargetID, snap[0].Ref.ImageID)
			}
			if len(snap[0].Vulnerabilities) != 1 {
				t.Fatalf("expected the previous result to be kept, got %+v", snap[0].Vulnerabilities)
			}
		})
	}
}

// staggerStack returns a watcher with two running containers and a stagger
// that never elapses within a test, so the second initial image stays queued
// for as long as the test runs.
func staggerStack(t *testing.T) (*Watcher, *mockDocker, *store.Store, chan scanner.ImageRef) {
	t.Helper()
	mock := newMockDocker()
	mock.containers = []container.Summary{
		{Image: "nginx:1.25", ImageID: "sha256:aaa111", Names: []string{"/web"}},
		{Image: "redis:7", ImageID: "sha256:ccc333", Names: []string{"/cache"}},
	}
	st := store.New()
	scanCh := make(chan scanner.ImageRef, 10)
	w := New(mock, st, scanCh, time.Hour, neverExclude, discardLogger())
	return w, mock, st, scanCh
}

func recvRef(t *testing.T, ch <-chan scanner.ImageRef) scanner.ImageRef {
	t.Helper()
	select {
	case r := <-ch:
		return r
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for a scan request")
		return scanner.ImageRef{}
	}
}

func waitRun(t *testing.T, done <-chan error) error {
	t.Helper()
	select {
	case err := <-done:
		return err
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not return")
		return nil
	}
}

func TestStartEventHandledDuringInitialStagger(t *testing.T) {
	t.Parallel()
	w, mock, st, scanCh := staggerStack(t)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- w.Run(ctx) }()

	if first := recvRef(t, scanCh); first.Image != "nginx" {
		t.Fatalf("expected nginx first, got %s", first)
	}

	mock.messages <- events.Message{
		Action: events.ActionStart,
		Actor: events.Actor{
			ID:         "container123abc",
			Attributes: map[string]string{"name": "late", "image": "alpine:3.21"},
		},
	}

	// The stagger is an hour: this only arrives if the event loop runs
	// while the initial queue is still waiting.
	if got := recvRef(t, scanCh); got.Image != "alpine" {
		t.Fatalf("expected alpine from the start event, got %s", got)
	}
	if _, ok := st.Get("alpine:3.21"); !ok {
		t.Fatal("container started during the stagger is not tracked")
	}

	cancel()
	if err := waitRun(t, done); err != nil {
		t.Fatalf("expected nil error, got %v", err)
	}
}

func TestEventsOpenedWithSince(t *testing.T) {
	t.Parallel()
	w, mock, _, _ := staggerStack(t)

	before := time.Now().Add(-time.Second)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- w.Run(ctx) }()

	deadline := time.After(5 * time.Second)
	for len(mock.eventsCalls()) == 0 {
		select {
		case <-deadline:
			t.Fatal("event stream was not opened")
		case <-time.After(time.Millisecond):
		}
	}
	cancel()
	_ = waitRun(t, done)
	after := time.Now().Add(time.Second)

	calls := mock.eventsCalls()
	if len(calls) != 1 {
		t.Fatalf("expected 1 Events call, got %d", len(calls))
	}
	sec, frac, ok := strings.Cut(calls[0].Since, ".")
	if !ok || len(frac) != 9 {
		t.Fatalf("since %q is not unix seconds with nanoseconds", calls[0].Since)
	}
	unix, err := strconv.ParseInt(sec, 10, 64)
	if err != nil {
		t.Fatalf("since %q: %v", calls[0].Since, err)
	}
	if unix < before.Unix() || unix > after.Unix() {
		t.Fatalf("since %q is not around the start of Run", calls[0].Since)
	}
}

func TestDieEventDuringInitialStagger(t *testing.T) {
	t.Parallel()
	w, mock, st, scanCh := staggerStack(t)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- w.Run(ctx) }()

	_ = recvRef(t, scanCh) // nginx; redis is still waiting for its stagger turn

	mock.messages <- events.Message{
		Action: events.ActionDie,
		Actor: events.Actor{
			ID:         "cache123",
			Attributes: map[string]string{"name": "cache", "image": "redis:7"},
		},
	}

	deadline := time.After(5 * time.Second)
	for {
		if _, ok := st.Get("redis:7"); !ok {
			break
		}
		select {
		case <-deadline:
			t.Fatal("container that died during the stagger is still tracked")
		case <-time.After(time.Millisecond):
		}
	}

	// A worker would pick up the queued image later: it must be skipped.
	if st.SetScanning("redis:7") {
		t.Fatal("orphaned image must not be scanned")
	}

	cancel()
	_ = waitRun(t, done)
}

func TestReplayedStartForInitialContainerIsIdempotent(t *testing.T) {
	t.Parallel()
	w, mock, st, scanCh := staggerStack(t)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- w.Run(ctx) }()

	_ = recvRef(t, scanCh) // nginx

	// Docker replays the start of a container that was also in the listing,
	// followed by a marker event that is handled after it.
	mock.messages <- events.Message{
		Action: events.ActionStart,
		Actor: events.Actor{
			ID:         "web123",
			Attributes: map[string]string{"name": "web", "image": "nginx:1.25"},
		},
	}
	mock.messages <- events.Message{
		Action: events.ActionStart,
		Actor: events.Actor{
			ID:         "marker123",
			Attributes: map[string]string{"name": "marker", "image": "alpine:3.21"},
		},
	}

	if got := recvRef(t, scanCh); got.Image != "alpine" {
		t.Fatalf("replayed start queued a duplicate scan: got %s", got)
	}
	if img, ok := st.Get("nginx:1.25"); !ok || img.Status != scanner.Pending {
		t.Fatalf("nginx state changed by replay: %+v ok=%v", img, ok)
	}
	for _, s := range st.Snapshot() {
		if s.Ref.Image == "nginx" && len(s.Containers) != 1 {
			t.Fatalf("expected 1 nginx container, got %v", s.Containers)
		}
	}

	cancel()
	_ = waitRun(t, done)
}

func TestShutdownDuringInitialStagger(t *testing.T) {
	t.Parallel()
	mock := newMockDocker()
	mock.containers = []container.Summary{
		{Image: "nginx:1.25", ImageID: "sha256:aaa111", Names: []string{"/web"}},
		{Image: "redis:7", ImageID: "sha256:ccc333", Names: []string{"/cache"}},
	}
	// Unbuffered and never read: the queueing goroutine blocks on its first
	// send, so Run can only return if that goroutine honors cancellation.
	scanCh := make(chan scanner.ImageRef)
	w := New(mock, store.New(), scanCh, time.Hour, neverExclude, discardLogger())

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- w.Run(ctx) }()

	cancel()
	if err := waitRun(t, done); err != nil {
		t.Fatalf("expected nil error, got %v", err)
	}
}

func TestEventStreamErrorDuringInitialStagger(t *testing.T) {
	t.Parallel()
	mock := newMockDocker()
	mock.containers = []container.Summary{
		{Image: "nginx:1.25", ImageID: "sha256:aaa111", Names: []string{"/web"}},
		{Image: "redis:7", ImageID: "sha256:ccc333", Names: []string{"/cache"}},
	}
	scanCh := make(chan scanner.ImageRef)
	w := New(mock, store.New(), scanCh, time.Hour, neverExclude, discardLogger())

	wantErr := fmt.Errorf("stream closed")
	mock.errCh <- wantErr

	done := make(chan error, 1)
	go func() { done <- w.Run(context.Background()) }()

	if err := waitRun(t, done); err == nil || err.Error() != wantErr.Error() {
		t.Fatalf("expected %v, got %v", wantErr, err)
	}
}
