package trivy

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestCheckCacheDir_WritableDirLeavesNoFiles(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()

	if err := CheckCacheDir(dir); err != nil {
		t.Fatalf("CheckCacheDir(%q) = %v, want nil", dir, err)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	if len(entries) != 0 {
		t.Errorf("CheckCacheDir left %d entries behind, want 0", len(entries))
	}
}

func TestCheckCacheDir_CreatesMissingDir(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "nested", "cache")

	if err := CheckCacheDir(dir); err != nil {
		t.Fatalf("CheckCacheDir(%q) = %v, want nil", dir, err)
	}

	info, err := os.Stat(dir)
	if err != nil {
		t.Fatalf("Stat: %v", err)
	}
	if !info.IsDir() {
		t.Errorf("%q is not a directory", dir)
	}
}

func TestCheckCacheDir_PathBelowFileFails(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	err := CheckCacheDir(filepath.Join(file, "cache"))
	if err == nil {
		t.Fatal("CheckCacheDir below a regular file = nil, want error")
	}
}

func TestCheckCacheDir_UnwritableDirFails(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("directory permissions are not enforced on Windows or for root")
	}
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatalf("Chmod: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })

	err := CheckCacheDir(dir)
	if err == nil {
		t.Fatal("CheckCacheDir on a read-only directory = nil, want error")
	}
	if !errors.Is(err, os.ErrPermission) {
		t.Errorf("CheckCacheDir error = %v, want a permission error", err)
	}
}
