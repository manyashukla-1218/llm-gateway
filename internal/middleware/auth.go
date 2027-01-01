package middleware

import (
	"crypto/subtle"
	"net/http"
	"strings"
)

// Auth requires "Authorization: Bearer <key>" where key is one of the configured gateway keys.
// keys maps a key to a user name. With no keys configured, every request is rejected.
func Auth(keys map[string]string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			token, ok := bearerToken(r)
			if !ok {
				unauthorized(w)
				return
			}
			name, valid := lookup(keys, token)
			if !valid {
				unauthorized(w)
				return
			}
			next.ServeHTTP(w, r.WithContext(withUser(r.Context(), name)))
		})
	}
}

func unauthorized(w http.ResponseWriter) {
	w.Header().Set("WWW-Authenticate", "Bearer")
	writeError(w, http.StatusUnauthorized, "missing or invalid API key")
}

func bearerToken(r *http.Request) (string, bool) {
	const prefix = "Bearer "
	h := r.Header.Get("Authorization")
	if len(h) <= len(prefix) || !strings.EqualFold(h[:len(prefix)], prefix) {
		return "", false
	}
	return strings.TrimSpace(h[len(prefix):]), true
}

// lookup compares the token with every key in constant time, so response time does not reveal how close a guess was.
func lookup(keys map[string]string, token string) (string, bool) {
	name, found := "", false
	for key, n := range keys {
		if subtle.ConstantTimeCompare([]byte(key), []byte(token)) == 1 {
			name, found = n, true
		}
	}
	return name, found
}
