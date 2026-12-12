package trivy

import (
	"fmt"
	"os"
)

// CheckCacheDir verifies that dir exists (creating it if needed) and that the
// current user can create files in it.
//
// Trivy reports an unwritable cache as an opaque database error on every scan.
// Checking once at startup turns that into a single actionable message, which
// matters when the container runs with a non-root `user:` and the cache volume
// was written by root.
func CheckCacheDir(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("creating cache directory %s: %w", dir, err)
	}
	f, err := os.CreateTemp(dir, ".vordr-write-test-*")
	if err != nil {
		return fmt.Errorf("cache directory %s is not writable: %w", dir, err)
	}
	name := f.Name()
	if err := f.Close(); err != nil {
		return fmt.Errorf("closing write test file in %s: %w", dir, err)
	}
	if err := os.Remove(name); err != nil {
		return fmt.Errorf("removing write test file in %s: %w", dir, err)
	}
	return nil
}
