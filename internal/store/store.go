// Package store keeps one row per chat request in SQLite, so usage can be summarised later.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	_ "modernc.org/sqlite" // SQLite driver written in pure Go (no CGO needed)
)

// ErrClosed is returned when the store is used after Close.
var ErrClosed = errors.New("store: closed")

var schema = []string{
	`CREATE TABLE IF NOT EXISTS requests (
		id            INTEGER PRIMARY KEY AUTOINCREMENT,
		created_at    INTEGER NOT NULL, -- unix seconds
		user          TEXT    NOT NULL,
		provider      TEXT    NOT NULL,
		model         TEXT    NOT NULL,
		status        INTEGER NOT NULL, -- HTTP status that was returned
		stream        INTEGER NOT NULL, -- 1 if the request was streamed
		fallback_used INTEGER NOT NULL, -- 1 if another provider had to answer
		latency_ms    INTEGER NOT NULL,
		input_tokens  INTEGER NOT NULL,
		output_tokens INTEGER NOT NULL
	)`,
	`CREATE INDEX IF NOT EXISTS idx_requests_created ON requests (created_at)`,
	`CREATE INDEX IF NOT EXISTS idx_requests_user ON requests (user, created_at)`,
}

// Record describes one finished request.
type Record struct {
	Time         time.Time // zero means "now"
	User         string
	Provider     string // "none" when no provider answered
	Model        string
	Status       int
	Stream       bool
	FallbackUsed bool
	LatencyMS    int64
	InputTokens  int
	OutputTokens int
}

// job is what travels through the queue: either a record to save, or a flush marker.
type job struct {
	rec   Record
	flush chan struct{}
}

// Store saves records with a background goroutine, so a request never waits for the database.
type Store struct {
	db    *sql.DB
	queue chan job
	done  chan struct{} // closed when the background writer has stopped

	mu     sync.RWMutex
	closed bool
}

// Open opens (and creates, if needed) the database at path. Use ":memory:" for a throw-away database.
func Open(path string) (*Store, error) {
	if path != ":memory:" {
		if dir := filepath.Dir(path); dir != "." {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return nil, fmt.Errorf("store: create directory: %w", err)
			}
		}
	}

	dsn := "file:" + path + "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("store: open: %w", err)
	}
	db.SetMaxOpenConns(1) // SQLite allows one writer at a time; this also keeps ":memory:" on one connection

	for _, stmt := range schema {
		if _, err := db.Exec(stmt); err != nil {
			db.Close()
			return nil, fmt.Errorf("store: create schema: %w", err)
		}
	}

	s := &Store{
		db:    db,
		queue: make(chan job, 256),
		done:  make(chan struct{}),
	}
	go s.worker()
	return s, nil
}

// worker saves queued records one by one until the queue is closed and empty.
func (s *Store) worker() {
	defer close(s.done)

	for j := range s.queue {
		if j.flush != nil {
			close(j.flush)
			continue
		}
		if err := s.insert(j.rec); err != nil {
			slog.Error("store: save usage record", "error", err)
		}
	}
}

func (s *Store) insert(r Record) error {
	t := r.Time
	if t.IsZero() {
		t = time.Now()
	}

	_, err := s.db.Exec(
		`INSERT INTO requests (created_at, user, provider, model, status, stream, fallback_used, latency_ms, input_tokens, output_tokens)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		t.Unix(), r.User, r.Provider, r.Model, r.Status, boolToInt(r.Stream), boolToInt(r.FallbackUsed),
		r.LatencyMS, r.InputTokens, r.OutputTokens,
	)
	return err
}

// Record queues a record and returns immediately. If the queue is full the record is dropped
// (and logged), because losing one statistic is better than slowing down a chat request.
func (s *Store) Record(r Record) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if s.closed {
		return
	}
	select {
	case s.queue <- job{rec: r}:
	default:
		slog.Warn("store: usage queue is full, record dropped")
	}
}

// Flush waits until every record queued before the call has been saved.
func (s *Store) Flush(ctx context.Context) error {
	marker := make(chan struct{})

	s.mu.RLock()
	if s.closed {
		s.mu.RUnlock()
		return ErrClosed
	}
	select {
	case s.queue <- job{flush: marker}:
		s.mu.RUnlock()
	case <-ctx.Done():
		s.mu.RUnlock()
		return ctx.Err()
	}

	select {
	case <-marker:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Close saves everything that is still queued, then closes the database. It is safe to call twice.
func (s *Store) Close() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	close(s.queue)
	s.mu.Unlock()

	<-s.done // wait for the writer to drain the queue
	return s.db.Close()
}

// ProviderStat is the usage of one provider.
type ProviderStat struct {
	Provider     string  `json:"provider"`
	Requests     int     `json:"requests"`
	InputTokens  int64   `json:"input_tokens"`
	OutputTokens int64   `json:"output_tokens"`
	AvgLatencyMS float64 `json:"avg_latency_ms"`
}

// Summary is the usage since a point in time.
type Summary struct {
	Since        time.Time      `json:"since"`
	Requests     int            `json:"requests"`
	Errors       int            `json:"errors"` // requests that returned status 400 or higher
	Streamed     int            `json:"streamed"`
	FallbackUsed int            `json:"fallback_used"`
	InputTokens  int64          `json:"input_tokens"`
	OutputTokens int64          `json:"output_tokens"`
	AvgLatencyMS float64        `json:"avg_latency_ms"`
	ByProvider   []ProviderStat `json:"by_provider"` // successful requests only
}

// Summary totals the requests since the given time. An empty user means all users.
func (s *Store) Summary(ctx context.Context, since time.Time, user string) (Summary, error) {
	sum := Summary{Since: since, ByProvider: []ProviderStat{}}

	// where is a fixed string; the values are passed separately as ? parameters (never glued into the SQL).
	const where = `created_at >= ? AND (? = '' OR user = ?)`
	args := []any{since.Unix(), user, user}

	err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*),
		        COALESCE(SUM(status >= 400), 0),
		        COALESCE(SUM(stream), 0),
		        COALESCE(SUM(fallback_used), 0),
		        COALESCE(SUM(input_tokens), 0),
		        COALESCE(SUM(output_tokens), 0),
		        COALESCE(AVG(latency_ms), 0)
		 FROM requests WHERE `+where, args...,
	).Scan(&sum.Requests, &sum.Errors, &sum.Streamed, &sum.FallbackUsed, &sum.InputTokens, &sum.OutputTokens, &sum.AvgLatencyMS)
	if err != nil {
		return Summary{}, fmt.Errorf("store: summary totals: %w", err)
	}

	rows, err := s.db.QueryContext(ctx,
		`SELECT provider,
		        COUNT(*),
		        COALESCE(SUM(input_tokens), 0),
		        COALESCE(SUM(output_tokens), 0),
		        COALESCE(AVG(latency_ms), 0)
		 FROM requests WHERE `+where+` AND status < 400
		 GROUP BY provider
		 ORDER BY COUNT(*) DESC, provider`, args...,
	)
	if err != nil {
		return Summary{}, fmt.Errorf("store: summary by provider: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var p ProviderStat
		if err := rows.Scan(&p.Provider, &p.Requests, &p.InputTokens, &p.OutputTokens, &p.AvgLatencyMS); err != nil {
			return Summary{}, fmt.Errorf("store: scan provider row: %w", err)
		}
		sum.ByProvider = append(sum.ByProvider, p)
	}
	if err := rows.Err(); err != nil {
		return Summary{}, fmt.Errorf("store: read provider rows: %w", err)
	}
	return sum, nil
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
