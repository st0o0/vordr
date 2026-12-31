package metrics

import (
	"sync/atomic"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/st0o0/vordr/internal/scanner"
)

type Snapshotter interface {
	Snapshot() []scanner.ImageState
}

type DBTimeFunc func() time.Time

type Collector struct {
	store         Snapshotter
	activeWorkers *atomic.Int64
	queueLen      func() int
	dbTime        DBTimeFunc
	vulnInfoOn    bool
	dbUpdated     *prometheus.Desc

	scanStatus    *prometheus.Desc
	vulnCount     *prometheus.Desc
	fixableCount  *prometheus.Desc
	vulnInfo      *prometheus.Desc
	scanTimestamp *prometheus.Desc
	scanDuration  *prometheus.Desc
	containerInfo *prometheus.Desc
	discovered    *prometheus.Desc
	pending       *prometheus.Desc
	scanned       *prometheus.Desc
	errors        *prometheus.Desc
	workersActive *prometheus.Desc
	queueLength   *prometheus.Desc
}

// NewCollector returns the vordr metrics collector. vulnInfo switches on the
// per-finding vordr_vulnerability_info metric.
func NewCollector(store Snapshotter, activeWorkers *atomic.Int64, queueLen func() int, dbTime DBTimeFunc, vulnInfo bool) *Collector {
	return &Collector{
		store:         store,
		activeWorkers: activeWorkers,
		queueLen:      queueLen,
		dbTime:        dbTime,
		vulnInfoOn:    vulnInfo,
		dbUpdated:     prometheus.NewDesc("vordr_trivy_db_updated_timestamp_seconds", "Unix timestamp of last Trivy vulnerability DB update", nil, nil),
		scanStatus:    prometheus.NewDesc("vordr_image_scan_status", "Image scan state (0=pending, 1=scanning, 2=scanned, 3=error)", []string{"image", "tag"}, nil),
		vulnCount:     prometheus.NewDesc("vordr_vulnerability_count", "Vulnerability count by severity", []string{"image", "tag", "severity"}, nil),
		fixableCount:  prometheus.NewDesc("vordr_fixable_count", "Fixable vulnerability count by severity", []string{"image", "tag", "severity"}, nil),
		vulnInfo:      prometheus.NewDesc("vordr_vulnerability_info", "One series per distinct finding of an image (value 1)", []string{"image", "tag", "vuln_id", "package", "installed_version", "fixed_version", "severity"}, nil),
		scanTimestamp: prometheus.NewDesc("vordr_scan_timestamp_seconds", "Unix timestamp of last scan", []string{"image", "tag"}, nil),
		scanDuration:  prometheus.NewDesc("vordr_scan_duration_seconds", "Duration of last scan in seconds", []string{"image", "tag"}, nil),
		containerInfo: prometheus.NewDesc("vordr_container_image_info", "Container to image mapping", []string{"container", "image", "tag"}, nil),
		discovered:    prometheus.NewDesc("vordr_images_discovered", "Total images discovered", nil, nil),
		pending:       prometheus.NewDesc("vordr_images_pending", "Images pending scan", nil, nil),
		scanned:       prometheus.NewDesc("vordr_images_scanned", "Images successfully scanned", nil, nil),
		errors:        prometheus.NewDesc("vordr_images_errors", "Images in error state", nil, nil),
		workersActive: prometheus.NewDesc("vordr_scan_workers_active", "Currently active scan workers", nil, nil),
		queueLength:   prometheus.NewDesc("vordr_scan_queue_length", "Current scan queue length", nil, nil),
	}
}

func (c *Collector) Describe(ch chan<- *prometheus.Desc) {
	ch <- c.scanStatus
	ch <- c.vulnCount
	ch <- c.fixableCount
	if c.vulnInfoOn {
		ch <- c.vulnInfo
	}
	ch <- c.scanTimestamp
	ch <- c.scanDuration
	ch <- c.containerInfo
	ch <- c.discovered
	ch <- c.pending
	ch <- c.scanned
	ch <- c.errors
	ch <- c.workersActive
	ch <- c.queueLength
	ch <- c.dbUpdated
}

func (c *Collector) Collect(ch chan<- prometheus.Metric) {
	states := c.store.Snapshot()

	var nPending, nScanned, nErrors int

	for _, s := range states {
		img := s.Ref.Image
		tag := s.Ref.Tag

		ch <- prometheus.MustNewConstMetric(c.scanStatus, prometheus.GaugeValue, float64(s.Status), img, tag)

		switch s.Status {
		case scanner.Pending:
			nPending++
		case scanner.Scanned:
			nScanned++
		case scanner.Error:
			nErrors++
		}

		// The last successful result stays visible while the image is rescanned
		// or a rescan failed; vordr_image_scan_status tells the states apart.
		if s.HasResult {
			for sev, count := range s.Counts {
				ch <- prometheus.MustNewConstMetric(c.vulnCount, prometheus.GaugeValue, float64(count), img, tag, sev)
			}
			for sev, count := range s.Fixable {
				ch <- prometheus.MustNewConstMetric(c.fixableCount, prometheus.GaugeValue, float64(count), img, tag, sev)
			}
			ch <- prometheus.MustNewConstMetric(c.scanTimestamp, prometheus.GaugeValue, float64(s.ScannedAt.Unix()), img, tag)
			ch <- prometheus.MustNewConstMetric(c.scanDuration, prometheus.GaugeValue, s.Duration.Seconds(), img, tag)
			if c.vulnInfoOn {
				c.collectVulnInfo(ch, img, tag, s.Vulnerabilities)
			}
		}

		for _, ctr := range s.Containers {
			ch <- prometheus.MustNewConstMetric(c.containerInfo, prometheus.GaugeValue, 1, ctr, img, tag)
		}
	}

	ch <- prometheus.MustNewConstMetric(c.discovered, prometheus.GaugeValue, float64(len(states)))
	ch <- prometheus.MustNewConstMetric(c.pending, prometheus.GaugeValue, float64(nPending))
	ch <- prometheus.MustNewConstMetric(c.scanned, prometheus.GaugeValue, float64(nScanned))
	ch <- prometheus.MustNewConstMetric(c.errors, prometheus.GaugeValue, float64(nErrors))
	ch <- prometheus.MustNewConstMetric(c.workersActive, prometheus.GaugeValue, float64(c.activeWorkers.Load()))
	ch <- prometheus.MustNewConstMetric(c.queueLength, prometheus.GaugeValue, float64(c.queueLen()))

	if t := c.dbTime(); !t.IsZero() {
		ch <- prometheus.MustNewConstMetric(c.dbUpdated, prometheus.GaugeValue, float64(t.Unix()))
	}
}

// collectVulnInfo emits one series per distinct finding. Trivy reports a
// finding once per target, so an image with several binaries can list the same
// finding repeatedly; a repeated label set would fail the whole scrape.
func (c *Collector) collectVulnInfo(ch chan<- prometheus.Metric, img, tag string, vulns []scanner.Vulnerability) {
	seen := make(map[scanner.Vulnerability]struct{}, len(vulns))
	for _, v := range vulns {
		if _, dup := seen[v]; dup {
			continue
		}
		seen[v] = struct{}{}
		ch <- prometheus.MustNewConstMetric(c.vulnInfo, prometheus.GaugeValue, 1,
			img, tag, v.ID, v.PkgName, v.InstalledVersion, v.FixedVersion, v.Severity)
	}
}
