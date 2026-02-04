package migration

import (
	"context"
	"log/slog"
)

type loggerKey struct{}

// InjectLogger puts a logger into a context.
func InjectLogger(ctx context.Context, logger *slog.Logger) context.Context {
	return context.WithValue(ctx, loggerKey{}, logger)
}

// ExtractLogger gets the logger back out.
func ExtractLogger(ctx context.Context) *slog.Logger {
	if l, ok := ctx.Value(loggerKey{}).(*slog.Logger); ok {
		return l
	}
	return slog.Default() // Fallback so it never panics
}
