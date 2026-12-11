package trivy

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

const serverVersionBody = `{"Version":"0.76.2","VulnerabilityDB":{"Version":2,"NextUpdate":"2026-12-12T07:12:25.561968387Z","UpdatedAt":"2026-12-11T07:12:25.5619691Z","DownloadedAt":"2026-12-11T12:46:48.930195677Z"}}`

func quietLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func serverChecker(url string) *DBChecker {
	return NewDBChecker(DBCheckerConfig{ServerURL: url, Interval: time.Hour, Logger: quietLogger()})
}

func TestParseVersionOutput(t *testing.T) {
	t.Parallel()
	raw := `{"Version":"0.76.1","VulnerabilityDB":{"Version":2,"UpdatedAt":"2026-11-03T13:13:42.304243913Z"}}`
	var ver versionOutput
	if err := json.Unmarshal([]byte(raw), &ver); err != nil {
		t.Fatal(err)
	}
	if ver.VulnerabilityDB.UpdatedAt.IsZero() {
		t.Fatal("expected non-zero UpdatedAt")
	}
}

func TestServerModeReportsServerDB(t *testing.T) {
	t.Parallel()
	var gotPath atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath.Store(r.URL.Path)
		_, _ = w.Write([]byte(serverVersionBody))
	}))
	defer srv.Close()

	// Trailing slash must not produce a double slash in the request path.
	checker := serverChecker(srv.URL + "/")
	checker.check(context.Background())

	if gotPath.Load() != "/version" {
		t.Fatalf("expected request to /version, got %v", gotPath.Load())
	}
	want := time.Date(2026, 12, 11, 7, 12, 25, 561969100, time.UTC)
	if got := checker.DBUpdatedAt(); !got.Equal(want) {
		t.Fatalf("expected %v, got %v", want, got)
	}
}

func TestServerModeNon200KeepsMetricAbsent(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	checker := serverChecker(srv.URL)
	checker.check(context.Background())

	if !checker.DBUpdatedAt().IsZero() {
		t.Fatalf("expected zero time, got %v", checker.DBUpdatedAt())
	}
}

func TestServerModeFailureKeepsLastValue(t *testing.T) {
	t.Parallel()
	var fail atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if fail.Load() {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		_, _ = w.Write([]byte(serverVersionBody))
	}))

	checker := serverChecker(srv.URL)
	checker.check(context.Background())
	first := checker.DBUpdatedAt()
	if first.IsZero() {
		t.Fatal("expected first check to succeed")
	}

	fail.Store(true)
	checker.check(context.Background())
	if got := checker.DBUpdatedAt(); !got.Equal(first) {
		t.Fatalf("expected last value %v after HTTP 500, got %v", first, got)
	}

	srv.Close()
	checker.check(context.Background())
	if got := checker.DBUpdatedAt(); !got.Equal(first) {
		t.Fatalf("expected last value %v after server went away, got %v", first, got)
	}
}

func TestServerModeMissingDBIsNotStored(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"Version":"0.76.2"}`))
	}))
	defer srv.Close()

	checker := serverChecker(srv.URL)
	checker.check(context.Background())

	if !checker.DBUpdatedAt().IsZero() {
		t.Fatalf("expected zero time when the server reports no DB, got %v", checker.DBUpdatedAt())
	}
}

func TestServerModeSendsToken(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		token      string
		header     string
		wantHeader string
		wantValue  string
	}{
		{name: "default header", token: "s3cret", wantHeader: "Trivy-Token", wantValue: "s3cret"},
		{name: "custom header", token: "s3cret", header: "X-Auth", wantHeader: "X-Auth", wantValue: "s3cret"},
		{name: "no token", wantHeader: "Trivy-Token", wantValue: ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var got atomic.Value
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				got.Store(r.Header.Get(tt.wantHeader))
				_, _ = w.Write([]byte(serverVersionBody))
			}))
			defer srv.Close()

			checker := NewDBChecker(DBCheckerConfig{
				ServerURL:   srv.URL,
				Token:       tt.token,
				TokenHeader: tt.header,
				Interval:    time.Hour,
				Logger:      quietLogger(),
			})
			checker.check(context.Background())

			if got.Load() != tt.wantValue {
				t.Fatalf("expected header %s=%q, got %q", tt.wantHeader, tt.wantValue, got.Load())
			}
		})
	}
}

func TestRunChecksImmediatelyAndStopsOnCancel(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(serverVersionBody))
	}))
	defer srv.Close()

	checker := serverChecker(srv.URL)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- checker.Run(ctx) }()

	deadline := time.Now().Add(5 * time.Second)
	for checker.DBUpdatedAt().IsZero() {
		if time.Now().After(deadline) {
			t.Fatal("startup check did not populate the DB timestamp")
		}
		time.Sleep(10 * time.Millisecond)
	}

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("expected nil error, got %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not return after cancel")
	}
}

func TestRunRetriesSoonAfterFailedCheck(t *testing.T) {
	t.Parallel()
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		// The server is not ready for the first two checks.
		if calls.Add(1) <= 2 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte(serverVersionBody))
	}))
	defer srv.Close()

	checker := serverChecker(srv.URL) // regular interval: one hour
	checker.retryAfter = 10 * time.Millisecond

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = checker.Run(ctx) }()

	deadline := time.Now().Add(5 * time.Second)
	for checker.DBUpdatedAt().IsZero() {
		if time.Now().After(deadline) {
			t.Fatalf("DB timestamp still missing after %d checks; failed checks must not wait a full interval", calls.Load())
		}
		time.Sleep(10 * time.Millisecond)
	}

	// After the success the checker is back on the regular interval.
	settled := calls.Load()
	time.Sleep(200 * time.Millisecond)
	if got := calls.Load(); got != settled {
		t.Fatalf("expected no further checks before the regular interval, got %d more", got-settled)
	}
}
