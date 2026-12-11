package retry

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"testing"
	"testing/synctest"
	"time"

	"github.com/st0o0/vordr/internal/scanner"
)

func TestBackoffEscalation(t *testing.T) {
	t.Parallel()
	scanCh := make(chan scanner.ImageRef, 10)
	q := New(scanCh, 15*time.Minute, discardLogger())
	ref := scanner.ImageRef{Image: "nginx", Tag: "latest"}

	q.Add(ref)
	q.mu.Lock()
	if q.backoffs["nginx:latest"] != 30*time.Second {
		t.Fatalf("expected 30s, got %v", q.backoffs["nginx:latest"])
	}
	q.mu.Unlock()

	q.Add(ref)
	q.mu.Lock()
	if q.backoffs["nginx:latest"] != 60*time.Second {
		t.Fatalf("expected 60s, got %v", q.backoffs["nginx:latest"])
	}
	q.mu.Unlock()

	q.Reset("nginx:latest")
	q.mu.Lock()
	if _, ok := q.backoffs["nginx:latest"]; ok {
		t.Fatal("expected backoff to be cleared after reset")
	}
	q.mu.Unlock()
}

func TestBackoffMaxCap(t *testing.T) {
	t.Parallel()
	scanCh := make(chan scanner.ImageRef, 10)
	q := New(scanCh, 2*time.Minute, discardLogger())
	ref := scanner.ImageRef{Image: "nginx", Tag: "latest"}

	for range 10 {
		q.Add(ref)
	}
	q.mu.Lock()
	if q.backoffs["nginx:latest"] > 2*time.Minute {
		t.Fatalf("exceeded max backoff: %v", q.backoffs["nginx:latest"])
	}
	q.mu.Unlock()
}

// The tests below run on synctest's fake clock: time.Sleep returns as soon as
// every goroutine in the bubble is blocked, so the real backoffs can be used.

func TestManyImagesRetriedTogether(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		scanCh := make(chan scanner.ImageRef, 64)
		q := startQueue(t, scanCh)

		for i := range 30 {
			q.Add(scanner.ImageRef{Image: fmt.Sprintf("img%d", i), Tag: "1"})
		}

		time.Sleep(29 * time.Second)
		synctest.Wait()
		if got := len(scanCh); got != 0 {
			t.Fatalf("expected no retries before the backoff elapsed, got %d", got)
		}

		time.Sleep(2 * time.Second)
		synctest.Wait()
		if got := len(scanCh); got != 30 {
			t.Fatalf("expected all 30 images retried after one backoff, got %d", got)
		}
	})
}

func TestShorterBackoffIsNotBlockedByLongerOne(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		scanCh := make(chan scanner.ImageRef, 8)
		q := startQueue(t, scanCh)

		slow := scanner.ImageRef{Image: "slow", Tag: "1"}
		fast := scanner.ImageRef{Image: "fast", Tag: "1"}

		// Three failures in a row put "slow" at a 2 minute backoff.
		q.Add(slow)
		q.Add(slow)
		q.Add(slow)
		q.Add(fast)

		time.Sleep(31 * time.Second)
		synctest.Wait()
		if got := len(scanCh); got != 1 {
			t.Fatalf("expected only the fast image after 31s, got %d", got)
		}
		if got := <-scanCh; got != fast {
			t.Fatalf("expected %v first, got %v", fast, got)
		}

		time.Sleep(90 * time.Second)
		synctest.Wait()
		if got := len(scanCh); got != 1 {
			t.Fatalf("expected the slow image after 2m, got %d", got)
		}
		if got := <-scanCh; got != slow {
			t.Fatalf("expected %v, got %v", slow, got)
		}
	})
}

func TestOnePendingRetryPerImage(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		scanCh := make(chan scanner.ImageRef, 8)
		q := startQueue(t, scanCh)

		ref := scanner.ImageRef{Image: "nginx", Tag: "latest"}
		q.Add(ref)
		q.Add(ref) // escalates to 60s and replaces the pending retry

		time.Sleep(31 * time.Second)
		synctest.Wait()
		if got := len(scanCh); got != 0 {
			t.Fatalf("expected the retry to be rescheduled to 60s, got %d after 31s", got)
		}

		time.Sleep(30 * time.Second)
		synctest.Wait()
		if got := len(scanCh); got != 1 {
			t.Fatalf("expected exactly one retry, got %d", got)
		}
	})
}

func TestNoDropBeyondFormerBufferSize(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		scanCh := make(chan scanner.ImageRef, 200)
		q := startQueue(t, scanCh)

		for i := range 150 {
			q.Add(scanner.ImageRef{Image: fmt.Sprintf("img%d", i), Tag: "1"})
		}

		time.Sleep(31 * time.Second)
		synctest.Wait()
		if got := len(scanCh); got != 150 {
			t.Fatalf("expected 150 retries, got %d", got)
		}
	})
}

func TestBusyWorkersDelayButDoNotLoseRetries(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		scanCh := make(chan scanner.ImageRef) // unbuffered: nobody is reading yet
		q := startQueue(t, scanCh)

		for i := range 5 {
			q.Add(scanner.ImageRef{Image: fmt.Sprintf("img%d", i), Tag: "1"})
		}

		time.Sleep(10 * time.Minute)
		synctest.Wait()

		seen := make(map[string]bool)
		for range 5 {
			seen[(<-scanCh).String()] = true
		}
		if len(seen) != 5 {
			t.Fatalf("expected 5 distinct retries, got %d", len(seen))
		}
	})
}

// startQueue runs q until the test ends. Must be called inside a synctest bubble.
func startQueue(t *testing.T, scanCh chan scanner.ImageRef) *Queue {
	t.Helper()
	q := New(scanCh, 15*time.Minute, discardLogger())
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = q.Run(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})
	return q
}

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}
