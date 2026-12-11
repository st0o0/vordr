package trivy

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os/exec"
	"strings"
	"sync/atomic"
	"time"
)

const (
	defaultTokenHeader = "Trivy-Token"
	localCheckTimeout  = 30 * time.Second
	serverCheckTimeout = 10 * time.Second
	maxVersionBody     = 1 << 20
	// failedCheckRetry is the wait after a failed check. A server that is
	// still downloading its DB at startup should not hide the metric for a
	// whole interval.
	failedCheckRetry = time.Minute
)

// DBCheckerConfig configures a DBChecker. With ServerURL empty the local
// Trivy DB in CacheDir is checked; otherwise the Trivy server is asked.
type DBCheckerConfig struct {
	CacheDir    string
	ServerURL   string
	Token       string // Trivy server token (TRIVY_TOKEN), optional
	TokenHeader string // header carrying the token, defaults to Trivy-Token
	Interval    time.Duration
	Logger      *slog.Logger
}

type DBChecker struct {
	cacheDir    string
	serverURL   string
	token       string
	tokenHeader string
	interval    time.Duration
	retryAfter  time.Duration
	httpClient  *http.Client
	dbTime      atomic.Pointer[time.Time]
	logger      *slog.Logger
}

func NewDBChecker(cfg DBCheckerConfig) *DBChecker {
	tokenHeader := cfg.TokenHeader
	if tokenHeader == "" {
		tokenHeader = defaultTokenHeader
	}
	return &DBChecker{
		cacheDir:    cfg.CacheDir,
		serverURL:   strings.TrimRight(cfg.ServerURL, "/"),
		token:       cfg.Token,
		tokenHeader: tokenHeader,
		interval:    cfg.Interval,
		retryAfter:  min(failedCheckRetry, cfg.Interval),
		httpClient:  &http.Client{Timeout: serverCheckTimeout},
		logger:      cfg.Logger,
	}
}

func (c *DBChecker) DBUpdatedAt() time.Time {
	if t := c.dbTime.Load(); t != nil {
		return *t
	}
	return time.Time{}
}

func (c *DBChecker) Run(ctx context.Context) error {
	timer := time.NewTimer(0)
	defer timer.Stop()

	// After a failure the next check comes sooner, backing off up to the
	// regular interval so a permanently failing check does not flood the log.
	retry := c.retryAfter

	for {
		select {
		case <-ctx.Done():
			return nil
		case <-timer.C:
		}

		if c.check(ctx) {
			retry = c.retryAfter
			timer.Reset(c.interval)
			continue
		}
		timer.Reset(retry)
		retry = min(retry*2, c.interval)
	}
}

// check queries the DB version once and reports whether a timestamp was stored.
func (c *DBChecker) check(ctx context.Context) bool {
	source := "local"
	fetch := c.fetchLocal
	if c.serverURL != "" {
		source = "server"
		fetch = c.fetchServer
	}

	out, err := fetch(ctx)
	if err != nil {
		if ctx.Err() == nil {
			c.logger.Error("db check failed", "event", "db_check_failed", "source", source, "error", err)
		}
		return false
	}

	var ver versionOutput
	if err := json.Unmarshal(out, &ver); err != nil {
		c.logger.Error("parse trivy version failed", "event", "db_check_failed", "source", source, "error", err)
		return false
	}

	t := ver.VulnerabilityDB.UpdatedAt
	if t.IsZero() {
		c.logger.Error("trivy version reports no vulnerability db", "event", "db_check_failed", "source", source)
		return false
	}

	c.dbTime.Store(&t)
	c.logger.Info("db check completed", "event", "db_check", "source", source, "updated_at", t)
	return true
}

func (c *DBChecker) fetchLocal(ctx context.Context) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, localCheckTimeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, "trivy", "version", "--format", "json", "--cache-dir", c.cacheDir)
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("trivy version: %w", err)
	}
	return out, nil
}

func (c *DBChecker) fetchServer(ctx context.Context) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.serverURL+"/version", nil)
	if err != nil {
		return nil, fmt.Errorf("build version request: %w", err)
	}
	if c.token != "" {
		req.Header.Set(c.tokenHeader, c.token)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("query trivy server version: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("trivy server version: unexpected status %d", resp.StatusCode)
	}

	out, err := io.ReadAll(io.LimitReader(resp.Body, maxVersionBody))
	if err != nil {
		return nil, fmt.Errorf("read trivy server version: %w", err)
	}
	return out, nil
}

type versionOutput struct {
	VulnerabilityDB struct {
		UpdatedAt time.Time `json:"UpdatedAt"`
	} `json:"VulnerabilityDB"`
}
