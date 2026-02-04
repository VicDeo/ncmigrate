package dummy

import (
	"context"
	"io"

	"github.com/vicdeo/ncmigrate/pkg/migration"
)

// Store is the dummy Storage implementation for dry runs.
type Store struct{}

// New creates a new dummy Storage.
func New() *Store {
	return &Store{}
}

// Ping checks if the storage is reachable.
func (s *Store) Ping(ctx context.Context) error {
	return nil
}

// Save logs the saved file, no action is taken, it's a dry run.
func (s *Store) Save(ctx context.Context, path string, r io.Reader) error {
	logger := migration.ExtractLogger(ctx)
	n, _ := io.Copy(io.Discard, r)
	logger.Info("DRY RUN", "path", path, "size_bytes", n)
	return nil
}
