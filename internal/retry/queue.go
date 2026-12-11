package retry

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/st0o0/vordr/internal/scanner"
)

// Queue re-queues failed scans after an exponential backoff. Every image has
// its own deadline, so the wait for one image never adds to another's.
type Queue struct {
	scanCh     chan<- scanner.ImageRef
	maxBackoff time.Duration
	mu         sync.Mutex
	backoffs   map[string]time.Duration
	pending    map[string]pendingRetry
	wake       chan struct{}
	logger     *slog.Logger
}

type pendingRetry struct {
	ref scanner.ImageRef
	due time.Time
}

const baseBackoff = 30 * time.Second

func New(scanCh chan<- scanner.ImageRef, maxBackoff time.Duration, logger *slog.Logger) *Queue {
	return &Queue{
		scanCh:     scanCh,
		maxBackoff: maxBackoff,
		backoffs:   make(map[string]time.Duration),
		pending:    make(map[string]pendingRetry),
		wake:       make(chan struct{}, 1),
		logger:     logger,
	}
}

// Add schedules a retry for ref. A retry already pending for the same image
// is replaced, so there is at most one per image.
func (q *Queue) Add(ref scanner.ImageRef) {
	key := ref.String()

	q.mu.Lock()
	current := q.backoffs[key]
	if current == 0 {
		current = baseBackoff
	} else {
		current *= 2
	}
	if current > q.maxBackoff {
		current = q.maxBackoff
	}
	q.backoffs[key] = current
	q.pending[key] = pendingRetry{ref: ref, due: time.Now().Add(current)}
	q.mu.Unlock()

	q.logger.Info("scheduling retry", "event", "retry_scheduled", "image", key, "backoff", current)

	select {
	case q.wake <- struct{}{}:
	default:
	}
}

func (q *Queue) Reset(image string) {
	q.mu.Lock()
	delete(q.backoffs, image)
	q.mu.Unlock()
}

func (q *Queue) Run(ctx context.Context) error {
	timer := time.NewTimer(time.Hour)
	defer timer.Stop()

	for {
		due, wait, hasPending := q.takeDue()

		for _, ref := range due {
			select {
			case <-ctx.Done():
				return nil
			case q.scanCh <- ref:
				q.logger.Debug("retry queued for scan", "event", "retry_sent", "image", ref.String())
			}
		}
		if len(due) > 0 {
			// Sending may have blocked on busy workers; look again before sleeping.
			continue
		}

		if !hasPending {
			select {
			case <-ctx.Done():
				return nil
			case <-q.wake:
			}
			continue
		}

		timer.Reset(wait)
		select {
		case <-ctx.Done():
			return nil
		case <-q.wake:
		case <-timer.C:
		}
	}
}

// takeDue removes and returns every retry whose deadline has passed. If none
// is due it reports how long to wait for the earliest one.
func (q *Queue) takeDue() (due []scanner.ImageRef, wait time.Duration, hasPending bool) {
	q.mu.Lock()
	defer q.mu.Unlock()

	now := time.Now()
	var earliest time.Time
	for key, item := range q.pending {
		if !item.due.After(now) {
			due = append(due, item.ref)
			delete(q.pending, key)
			continue
		}
		if earliest.IsZero() || item.due.Before(earliest) {
			earliest = item.due
		}
	}

	if earliest.IsZero() {
		return due, 0, false
	}
	return due, earliest.Sub(now), true
}
