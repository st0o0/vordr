package trivy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

type CLI struct {
	cacheDir  string
	serverURL string
	timeout   time.Duration
}

func NewCLI(cacheDir string, timeout time.Duration, serverURL string) *CLI {
	return &CLI{
		cacheDir:  cacheDir,
		serverURL: serverURL,
		timeout:   timeout,
	}
}

type ScanResult struct {
	Counts          map[string]int // severity → total count
	Fixable         map[string]int // severity → fixable count
	Vulnerabilities []Vulnerability
}

type Vulnerability struct {
	ID               string
	PkgName          string
	InstalledVersion string
	FixedVersion     string
	Severity         string
}

type trivyReport struct {
	Results []trivyResult `json:"Results"`
}

type trivyResult struct {
	Vulnerabilities []vulnerability `json:"Vulnerabilities"`
}

type vulnerability struct {
	VulnerabilityID  string `json:"VulnerabilityID"`
	PkgName          string `json:"PkgName"`
	InstalledVersion string `json:"InstalledVersion"`
	FixedVersion     string `json:"FixedVersion"`
	Severity         string `json:"Severity"`
}

// javaDBMetadata is the file Trivy itself checks to decide whether a Java index
// database is present below its cache directory. The database file alone is not
// enough: it exists while a download is still running or after an interrupted one.
const javaDBMetadata = "java-db/metadata.json"

// scanArgs builds the trivy command line for one image.
//
// In standalone mode the Java DB is not refreshed on every scan, but Trivy
// refuses --skip-java-db-update while no Java DB exists yet (fresh cache), so
// the flag is only passed once the database has been downloaded.
//
// Known limitation: after that first download the Java DB is never refreshed,
// because the flag also switches off Trivy's own update schedule. Dropping the
// flag would fix that, but then several workers can download the database at the
// same time whenever an update is due. See "Known limitations" in the README.
func (c *CLI) scanArgs(imageRef string) []string {
	args := []string{"image", "--format", "json", "--scanners", "vuln", "--quiet"}
	if c.serverURL != "" {
		args = append(args, "--server", c.serverURL)
	} else {
		args = append(args, "--cache-dir", c.cacheDir)
		if _, err := os.Stat(filepath.Join(c.cacheDir, filepath.FromSlash(javaDBMetadata))); err == nil {
			args = append(args, "--skip-java-db-update")
		}
	}
	return append(args, imageRef)
}

func (c *CLI) Scan(ctx context.Context, imageRef string) (*ScanResult, error) {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, "trivy", c.scanArgs(imageRef)...)

	out, err := cmd.Output()
	if err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return nil, fmt.Errorf("scan timed out after %s", c.timeout)
		}
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return nil, fmt.Errorf("trivy exited %d: %s", exitErr.ExitCode(), string(exitErr.Stderr))
		}
		return nil, fmt.Errorf("trivy exec: %w", err)
	}

	return parseReport(out)
}

func parseReport(data []byte) (*ScanResult, error) {
	var report trivyReport
	if err := json.Unmarshal(data, &report); err != nil {
		return nil, fmt.Errorf("parse trivy output: %w", err)
	}

	result := &ScanResult{
		Counts:  make(map[string]int),
		Fixable: make(map[string]int),
	}

	for _, r := range report.Results {
		for _, v := range r.Vulnerabilities {
			sev := v.Severity
			if sev == "" {
				sev = "UNKNOWN"
			}
			result.Counts[sev]++
			if v.FixedVersion != "" {
				result.Fixable[sev]++
			}
			result.Vulnerabilities = append(result.Vulnerabilities, Vulnerability{
				ID:               v.VulnerabilityID,
				PkgName:          v.PkgName,
				InstalledVersion: v.InstalledVersion,
				FixedVersion:     v.FixedVersion,
				Severity:         sev,
			})
		}
	}

	return result, nil
}
