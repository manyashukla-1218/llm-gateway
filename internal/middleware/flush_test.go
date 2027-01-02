package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// Streaming needs Flush to reach the real response writer through the logging middleware.
func TestLoggingKeepsFlushWorking(t *testing.T) {
	var flushErr error

	h := Logging(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("piece"))
		flushErr = http.NewResponseController(w).Flush()
	}))

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))

	if flushErr != nil {
		t.Fatalf("Flush returned an error: %v", flushErr)
	}
	if !rec.Flushed {
		t.Error("response was not flushed through the logging middleware")
	}
}
