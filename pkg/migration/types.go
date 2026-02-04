package migration

import (
	"context"
	"io"
)

// AppParser defines the behavior for a specific app and version.
type AppParser interface {
	AppID() string
	Version() int
	HandleEntry(ctx context.Context, path string, r io.Reader) error
}

// Storage defines the common methods for storing the filesystem items.
type Storage interface {
	// Ping checks if the storage is reachable.
	Ping(ctx context.Context) error
	// Save persists the content of r to the given path.
	Save(ctx context.Context, path string, r io.Reader) error
}
