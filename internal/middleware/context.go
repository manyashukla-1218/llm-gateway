package middleware

import "context"

type ctxKey int

const (
	userKey ctxKey = iota
	holderKey
)

// holder lets the logging layer (outside) see the user that the auth layer (inside) found.
type holder struct{ user string }

// UserFromContext returns the authenticated user name, or an empty string.
func UserFromContext(ctx context.Context) string {
	u, _ := ctx.Value(userKey).(string)
	return u
}

func withUser(ctx context.Context, name string) context.Context {
	if h, ok := ctx.Value(holderKey).(*holder); ok {
		h.user = name
	}
	return context.WithValue(ctx, userKey, name)
}
