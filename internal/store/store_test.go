package store

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

func newTestStore(t *testing.T) *Store {
	t.Helper()

	s, err := Open(":memory:")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func flush(t *testing.T, s *Store) {
	t.Helper()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := s.Flush(ctx); err != nil {
		t.Fatalf("Flush: %v", err)
	}
}

func seed(s *Store) {
	now := time.Now()
	for _, r := range []Record{
		{Time: now, User: "alice", Provider: "groq", Model: "m", Status: 200, LatencyMS: 100, InputTokens: 10, OutputTokens: 20},
		{Time: now, User: "alice", Provider: "gemini", Model: "m", Status: 200, Stream: true, FallbackUsed: true, LatencyMS: 300, InputTokens: 5, OutputTokens: 5},
		{Time: now, User: "bob", Provider: "groq", Model: "m", Status: 200, LatencyMS: 200, InputTokens: 1, OutputTokens: 1},
		{Time: now, User: "bob", Provider: "none", Model: "", Status: 502, LatencyMS: 1000},
	} {
		s.Record(r)
	}
}

func TestSummaryTotals(t *testing.T) {
	s := newTestStore(t)
	seed(s)
	flush(t, s)

	sum, err := s.Summary(context.Background(), time.Now().Add(-time.Hour), "")
	if err != nil {
		t.Fatalf("Summary: %v", err)
	}

	if sum.Requests != 4 || sum.Errors != 1 || sum.Streamed != 1 || sum.FallbackUsed != 1 {
		t.Errorf("counts = %+v", sum)
	}
	if sum.InputTokens != 16 || sum.OutputTokens != 26 {
		t.Errorf("tokens = %d/%d, want 16/26", sum.InputTokens, sum.OutputTokens)
	}
	if sum.AvgLatencyMS != 400 {
		t.Errorf("AvgLatencyMS = %v, want 400", sum.AvgLatencyMS)
	}

	// Only successful requests are counted per provider, so "none" does not appear.
	if len(sum.ByProvider) != 2 {
		t.Fatalf("ByProvider = %+v, want 2 entries", sum.ByProvider)
	}
	groq, gemini := sum.ByProvider[0], sum.ByProvider[1]
	if groq.Provider != "groq" || groq.Requests != 2 || groq.InputTokens != 11 || groq.OutputTokens != 21 || groq.AvgLatencyMS != 150 {
		t.Errorf("groq = %+v", groq)
	}
	if gemini.Provider != "gemini" || gemini.Requests != 1 {
		t.Errorf("gemini = %+v", gemini)
	}
}

func TestSummaryFiltersByUser(t *testing.T) {
	s := newTestStore(t)
	seed(s)
	flush(t, s)

	sum, err := s.Summary(context.Background(), time.Now().Add(-time.Hour), "alice")
	if err != nil {
		t.Fatalf("Summary: %v", err)
	}
	if sum.Requests != 2 || sum.Errors != 0 {
		t.Errorf("alice: requests=%d errors=%d, want 2 and 0", sum.Requests, sum.Errors)
	}
}

func TestSummaryFiltersBySince(t *testing.T) {
	s := newTestStore(t)
	s.Record(Record{Time: time.Now().Add(-48 * time.Hour), User: "alice", Provider: "groq", Status: 200})
	s.Record(Record{Time: time.Now(), User: "alice", Provider: "groq", Status: 200})
	flush(t, s)

	sum, err := s.Summary(context.Background(), time.Now().Add(-time.Hour), "")
	if err != nil {
		t.Fatalf("Summary: %v", err)
	}
	if sum.Requests != 1 {
		t.Errorf("requests = %d, want 1 (the old one is outside the window)", sum.Requests)
	}

	future, err := s.Summary(context.Background(), time.Now().Add(time.Hour), "")
	if err != nil {
		t.Fatalf("Summary: %v", err)
	}
	if future.Requests != 0 || future.ByProvider == nil || len(future.ByProvider) != 0 {
		t.Errorf("empty window should give zero requests and an empty (not nil) list: %+v", future)
	}
}

func TestSummaryDoesNotMixUpUserNames(t *testing.T) {
	s := newTestStore(t)
	// A user name that looks like SQL must be treated as plain text.
	s.Record(Record{User: "x' OR '1'='1", Provider: "groq", Status: 200})
	s.Record(Record{User: "alice", Provider: "groq", Status: 200})
	flush(t, s)

	sum, err := s.Summary(context.Background(), time.Now().Add(-time.Hour), "x' OR '1'='1")
	if err != nil {
		t.Fatalf("Summary: %v", err)
	}
	if sum.Requests != 1 {
		t.Errorf("requests = %d, want 1", sum.Requests)
	}
}

func TestRecordFromManyGoroutines(t *testing.T) {
	s := newTestStore(t)

	const n = 50
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s.Record(Record{User: "alice", Provider: "groq", Status: 200, InputTokens: 1})
		}()
	}
	wg.Wait()
	flush(t, s)

	sum, err := s.Summary(context.Background(), time.Now().Add(-time.Hour), "")
	if err != nil {
		t.Fatalf("Summary: %v", err)
	}
	if sum.Requests != n || sum.InputTokens != n {
		t.Errorf("requests=%d tokens=%d, want %d and %d", sum.Requests, sum.InputTokens, n, n)
	}
}

func TestCloseIsSafe(t *testing.T) {
	s, err := Open(":memory:")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}

	s.Record(Record{User: "alice", Provider: "groq", Status: 200})

	if err := s.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}

	// Using a closed store must not panic.
	s.Record(Record{User: "alice"})
	if err := s.Flush(context.Background()); !errors.Is(err, ErrClosed) {
		t.Errorf("Flush after Close = %v, want ErrClosed", err)
	}
}

func TestFlushRespectsContext(t *testing.T) {
	s := newTestStore(t)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	// The queue has room, so the marker may still be accepted; either outcome must not hang.
	done := make(chan struct{})
	go func() {
		s.Flush(ctx)
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Flush did not return for a cancelled context")
	}
}
