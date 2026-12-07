package worker

import (
	"context"
	"log/slog"
	"sync/atomic"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/st0o0/vordr/internal/retry"
	"github.com/st0o0/vordr/internal/scanner"
	"github.com/st0o0/vordr/internal/store"
	"github.com/st0o0/vordr/internal/trivy"
)

type Scanner interface {
	Scan(ctx context.Context, imageRef string) (*trivy.ScanResult, error)
}

type PoolConfig struct {
	Workers       int
	ScanCh        <-chan scanner.ImageRef
	Store         *store.Store
	Scanner       Scanner
	AlertSeverity string
	RetryQueue    *retry.Queue
	Logger        *slog.Logger
}

type Pool struct {
	workers       int
	scanCh        <-chan scanner.ImageRef
	store         *store.Store
	scanner       Scanner
	ActiveWorkers atomic.Int64
	alertSeverity string
	retryQueue    *retry.Queue
	logger        *slog.Logger
}

func NewPool(cfg PoolConfig) *Pool {
	return &Pool{
		workers:       cfg.Workers,
		scanCh:        cfg.ScanCh,
		store:         cfg.Store,
		scanner:       cfg.Scanner,
		alertSeverity: cfg.AlertSeverity,
		retryQueue:    cfg.RetryQueue,
		logger:        cfg.Logger,
	}
}

func (p *Pool) Run(ctx context.Context) error {
	g, ctx := errgroup.WithContext(ctx)

	for range p.workers {
		g.Go(func() error {
			for {
				select {
				case <-ctx.Done():
					return nil
				case ref, ok := <-p.scanCh:
					if !ok {
						return nil
					}
					p.scan(ctx, ref)
				}
			}
		})
	}

	return g.Wait()
}

func (p *Pool) scan(ctx context.Context, ref scanner.ImageRef) {
	key := ref.String()

	if !p.store.SetScanning(key) {
		p.logger.Debug("skipping already-scanning image", "event", "scan_skipped", "image", key)
		return
	}

	p.ActiveWorkers.Add(1)
	defer p.ActiveWorkers.Add(-1)

	p.logger.Info("scanning image", "event", "scan_started", "image", key)
	start := time.Now()

	result, err := p.scanner.Scan(ctx, ref.ScanTarget())
	duration := time.Since(start)

	if err != nil {
		if ctx.Err() != nil {
			return
		}
		p.logger.Error("scan failed", "event", "scan_failed", "image", key, "error", err, "duration", duration)
		p.store.SetError(key, err.Error())
		if p.retryQueue != nil {
			p.retryQueue.Add(ref)
		}
		return
	}

	vulns := make([]scanner.Vulnerability, len(result.Vulnerabilities))
	for i, v := range result.Vulnerabilities {
		vulns[i] = scanner.Vulnerability(v)
	}

	p.store.UpdateResult(key, result.Counts, result.Fixable, vulns, duration)

	if p.retryQueue != nil {
		p.retryQueue.Reset(key)
	}

	if img, ok := p.store.Get(key); ok && img.PreviousVulnIDs != nil {
		var newCVEs []string
		var alertWorthy int
		for _, v := range vulns {
			if !img.PreviousVulnIDs[v.ID] {
				newCVEs = append(newCVEs, v.ID)
				if scanner.MeetsThreshold(v.Severity, p.alertSeverity) {
					alertWorthy++
				}
			}
		}
		if len(newCVEs) > 0 {
			p.logger.Warn("new CVEs detected", "event", "new_cves_detected",
				"image", key, "new_count", len(newCVEs), "alert_worthy", alertWorthy, "cves", newCVEs)
		}
	}

	p.logger.Info("scan complete", "event", "scan_completed", "image", key, "duration", duration, "counts", result.Counts)
}
