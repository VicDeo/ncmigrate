// Package v1 provides a parser for the files app
package v1

import (
	"context"
	"io"
	"path"
	"strings"

	"github.com/vicdeo/ncmigrate/pkg/migration"
)

type options struct {
	storage   migration.Storage
	namespace string
}

// Option defines a configuration function for customizing the FilesParser.
type Option func(*options)

// FilesParser defines the FilesParser options
type FilesParser struct {
	cfg options
}

func (p *FilesParser) AppID() string { return "files" }
func (p *FilesParser) Version() int  { return 1 }

func WithNamespace(path string) Option {
	return func(o *options) {
		o.namespace = path
	}
}

// NewParser returns the parser with the options applied
func NewParser(storage migration.Storage, opts ...Option) *FilesParser {
	o := options{
		namespace: "",
		storage:   storage,
	}

	// Apply every option passed by the user
	for _, opt := range opts {
		if opt != nil {
			opt(&o)
		}
	}

	return &FilesParser{cfg: o}
}

// HandleEntry extracts a single file.
func (p *FilesParser) HandleEntry(ctx context.Context, pathStr string, r io.Reader) error {
	logger := migration.ExtractLogger(ctx)
	logger.Debug("files parser reached")

	// Not a bug, intentionally as real files are under files/files/
	// The app name has been already cut off but we still have prefixes
	// files/ and files_versions/.
	if !strings.HasPrefix(pathStr, "files/") {
		// Skip versions and metadata.
		// TODO: add them to skipped
		return nil
	}

	logger.Debug("files parser passed prefix check")

	trimmedPath := strings.TrimPrefix(pathStr, "files/")
	importPath := path.Join(p.cfg.namespace, trimmedPath)

	return p.cfg.storage.Save(ctx, importPath, r)
}
