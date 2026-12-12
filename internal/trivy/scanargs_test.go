package trivy

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestScanArgs_StandaloneFreshCacheDoesNotSkipJavaDB(t *testing.T) {
	t.Parallel()
	cache := t.TempDir()
	cli := NewCLI(cache, time.Minute, "")

	got := cli.scanArgs("nginx:1.31")

	want := []string{"image", "--format", "json", "--scanners", "vuln", "--quiet", "--cache-dir", cache, "nginx:1.31"}
	if !slices.Equal(got, want) {
		t.Errorf("scanArgs = %v, want %v", got, want)
	}
}

func TestScanArgs_StandaloneWithJavaDBSkipsUpdate(t *testing.T) {
	t.Parallel()
	cache := t.TempDir()
	dbFile := filepath.Join(cache, filepath.FromSlash(javaDBMetadata))
	if err := os.MkdirAll(filepath.Dir(dbFile), 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	if err := os.WriteFile(dbFile, []byte("db"), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	cli := NewCLI(cache, time.Minute, "")

	got := cli.scanArgs("nginx:1.31")

	want := []string{"image", "--format", "json", "--scanners", "vuln", "--quiet", "--cache-dir", cache, "--skip-java-db-update", "nginx:1.31"}
	if !slices.Equal(got, want) {
		t.Errorf("scanArgs = %v, want %v", got, want)
	}
}

func TestScanArgs_StandaloneJavaDBWithoutMetadataDoesNotSkipUpdate(t *testing.T) {
	t.Parallel()
	cache := t.TempDir()
	dbFile := filepath.Join(cache, "java-db", "trivy-java.db")
	if err := os.MkdirAll(filepath.Dir(dbFile), 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	if err := os.WriteFile(dbFile, []byte("partial"), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	cli := NewCLI(cache, time.Minute, "")

	got := cli.scanArgs("nginx:1.31")

	want := []string{"image", "--format", "json", "--scanners", "vuln", "--quiet", "--cache-dir", cache, "nginx:1.31"}
	if !slices.Equal(got, want) {
		t.Errorf("scanArgs = %v, want %v", got, want)
	}
}

func TestScanArgs_ServerModeUsesServerOnly(t *testing.T) {
	t.Parallel()
	cli := NewCLI(t.TempDir(), time.Minute, "http://trivy:4954")

	got := cli.scanArgs("nginx:1.31")

	want := []string{"image", "--format", "json", "--scanners", "vuln", "--quiet", "--server", "http://trivy:4954", "nginx:1.31"}
	if !slices.Equal(got, want) {
		t.Errorf("scanArgs = %v, want %v", got, want)
	}
}
