package provider

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

// sseServer returns a fake server that answers every request with the given status and body.
func sseServer(status int, body string) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(status)
		io.WriteString(w, body)
	}))
}

// collectPieces returns a slice that fills up with the emitted pieces, and the emit function that fills it.
func collectPieces() (*[]string, StreamFunc) {
	var got []string
	return &got, func(d string) error {
		got = append(got, d)
		return nil
	}
}

func TestReadSSE(t *testing.T) {
	input := "event: message\n: a comment\ndata: one\n\ndata:two\n\ndata: [DONE]\n\ndata: after\n"

	var got []string
	err := readSSE(strings.NewReader(input), func(data string) (bool, error) {
		got = append(got, data)
		return data == "[DONE]", nil
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	want := []string{"one", "two", "[DONE]"}
	if !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestReadSSEHandlerError(t *testing.T) {
	boom := errors.New("boom")

	err := readSSE(strings.NewReader("data: x\n"), func(string) (bool, error) {
		return false, boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("error = %v, want boom", err)
	}
}
