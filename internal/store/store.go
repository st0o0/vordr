package store

import (
	"slices"
	"sync"
	"time"

	"github.com/st0o0/vordr/internal/scanner"
)

// DefaultRetention is how long the result of an image without running
// containers is kept when no retention is given.
const DefaultRetention = 6 * time.Hour

// Store tracks the scan state per image:tag. An image whose last container
// stopped is kept as a hidden orphan for the retention period, so a restart
// of the same image reuses the result instead of triggering a new scan.
type Store struct {
	mu        sync.RWMutex
	images    map[string]*entry
	retention time.Duration
	now       func() time.Time
}

type entry struct {
	ref             scanner.ImageRef
	status          scanner.Status
	containers      []string
	counts          map[string]int
	fixable         map[string]int
	scannedAt       time.Time
	duration        time.Duration
	errMsg          string
	vulns           []scanner.Vulnerability
	previousVulnIDs map[string]bool
	orphanedAt      time.Time // set while no container uses the image
	resultStale     bool      // set while the stored result describes an older image ID
}

func (e *entry) orphaned() bool {
	return len(e.containers) == 0
}

// hasResult reports whether the stored result describes the image as it is
// now. It stays true while the image is rescanned or a rescan failed.
func (e *entry) hasResult() bool {
	return !e.scannedAt.IsZero() && !e.resultStale && e.status != scanner.Pending
}

func New() *Store {
	return NewWithRetention(DefaultRetention)
}

// NewWithRetention returns a store that keeps results of images without
// running containers for the given duration.
func NewWithRetention(retention time.Duration) *Store {
	return &Store{
		images:    make(map[string]*entry),
		retention: retention,
		now:       time.Now,
	}
}

// Add registers container as a user of ref and reports whether the image
// needs to be scanned.
func (s *Store) Add(ref scanner.ImageRef, container string) (needsScan bool) {
	key := ref.String()
	s.mu.Lock()
	defer s.mu.Unlock()

	s.purgeExpired()

	e, exists := s.images[key]
	if !exists {
		s.images[key] = &entry{
			ref:        ref,
			status:     scanner.Pending,
			containers: []string{container},
		}
		return true
	}

	wasOrphaned := e.orphaned()
	if !slices.Contains(e.containers, container) {
		e.containers = append(e.containers, container)
	}
	e.orphanedAt = time.Time{}

	// Same image:tag, different image: the stored result no longer applies.
	// The old vulnerabilities stay until the new result arrives so delta
	// detection covers the update.
	if ref.ImageID != "" && e.ref.ImageID != "" && ref.ImageID != e.ref.ImageID {
		e.ref.ImageID = ref.ImageID
		e.status = scanner.Pending
		e.errMsg = ""
		e.resultStale = true
		return true
	}
	if e.ref.ImageID == "" {
		e.ref.ImageID = ref.ImageID
	}

	// A scan queued while the entry was orphaned was skipped, so an entry
	// that never reached a result has to be queued again.
	if wasOrphaned && (e.status == scanner.Pending || e.status == scanner.Error) {
		e.status = scanner.Pending
		return true
	}

	return false
}

func (s *Store) Remove(container string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.purgeExpired()

	for _, e := range s.images {
		idx := slices.Index(e.containers, container)
		if idx < 0 {
			continue
		}
		e.containers = slices.Delete(e.containers, idx, idx+1)
		if e.orphaned() {
			e.orphanedAt = s.now()
		}
		return
	}
}

// purgeExpired drops orphans older than the retention. Callers hold s.mu.
func (s *Store) purgeExpired() {
	now := s.now()
	for key, e := range s.images {
		if e.orphaned() && now.Sub(e.orphanedAt) >= s.retention {
			delete(s.images, key)
		}
	}
}

func (s *Store) SetScanning(image string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	e, ok := s.images[image]
	if !ok || e.orphaned() {
		return false
	}
	if e.status == scanner.Scanning {
		return false
	}
	e.status = scanner.Scanning
	return true
}

func (s *Store) UpdateResult(image string, counts, fixable map[string]int, vulns []scanner.Vulnerability, duration time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()

	e, ok := s.images[image]
	if !ok {
		return
	}
	if e.vulns != nil {
		prev := make(map[string]bool, len(e.vulns))
		for _, v := range e.vulns {
			prev[v.ID] = true
		}
		e.previousVulnIDs = prev
	}
	e.status = scanner.Scanned
	e.counts = counts
	e.fixable = fixable
	e.vulns = vulns
	e.scannedAt = s.now()
	e.duration = duration
	e.errMsg = ""
	e.resultStale = false
}

func (s *Store) SetError(image string, errMsg string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	e, ok := s.images[image]
	if !ok {
		return
	}
	e.status = scanner.Error
	e.errMsg = errMsg
}

// Snapshot returns the state of every image that has at least one container.
func (s *Store) Snapshot() []scanner.ImageState {
	s.mu.RLock()
	defer s.mu.RUnlock()

	out := make([]scanner.ImageState, 0, len(s.images))
	for _, e := range s.images {
		if e.orphaned() {
			continue
		}

		containers := make([]string, len(e.containers))
		copy(containers, e.containers)

		state := scanner.ImageState{
			Ref:        e.ref,
			Status:     e.status,
			Containers: containers,
			HasResult:  e.hasResult(),
			ScannedAt:  e.scannedAt,
			Duration:   e.duration,
			Error:      e.errMsg,
		}

		if e.counts != nil {
			state.Counts = make(map[string]int, len(e.counts))
			for k, v := range e.counts {
				state.Counts[k] = v
			}
		}
		if e.fixable != nil {
			state.Fixable = make(map[string]int, len(e.fixable))
			for k, v := range e.fixable {
				state.Fixable[k] = v
			}
		}

		if e.vulns != nil {
			state.Vulnerabilities = slices.Clone(e.vulns)
		}

		if e.previousVulnIDs != nil {
			state.PreviousVulnIDs = make(map[string]bool, len(e.previousVulnIDs))
			for k, v := range e.previousVulnIDs {
				state.PreviousVulnIDs[k] = v
			}
		}

		out = append(out, state)
	}
	return out
}

func (s *Store) Get(key string) (scanner.ImageState, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	e, ok := s.images[key]
	if !ok || e.orphaned() {
		return scanner.ImageState{}, false
	}

	state := scanner.ImageState{
		Ref:    e.ref,
		Status: e.status,
	}

	if e.previousVulnIDs != nil {
		state.PreviousVulnIDs = make(map[string]bool, len(e.previousVulnIDs))
		for k, v := range e.previousVulnIDs {
			state.PreviousVulnIDs[k] = v
		}
	}

	return state, true
}

// Images returns the refs of every image that has at least one container.
func (s *Store) Images() []scanner.ImageRef {
	s.mu.RLock()
	defer s.mu.RUnlock()

	out := make([]scanner.ImageRef, 0, len(s.images))
	for _, e := range s.images {
		if e.orphaned() {
			continue
		}
		out = append(out, e.ref)
	}
	return out
}
