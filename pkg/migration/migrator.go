package migration

import (
	"archive/zip"
	"context"
	"fmt"
	"log/slog"
	"os"
	"strings"
)

// Migrator contains migration metadata.
type Migrator struct {
	// Key: app_id (e.g., "files")
	// Value: A map of versions (e.g., 1 -> ParserInstance)
	registry map[string]map[int]AppParser
	// Manifest is an exported package description
	Manifest    *Manifest
	logger      *slog.Logger
	failOnError bool
}

// NewMigrator creates a default Migrator.
func NewMigrator(r *zip.Reader, logger *slog.Logger, opts ...Option) (*Migrator, error) {
	if logger == nil {
		logger = slog.Default()
	}

	m := &Migrator{
		registry: make(map[string]map[int]AppParser),
		logger:   logger,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(m)
		}
	}

	manifest := &Manifest{}
	legacyManifest := &Manifest{Apps: make(map[string]int)}
	user := &User{}

	targets := map[string]any{
		"manifest.json":          manifest,
		"user.json":              user,
		"migrator_versions.json": &legacyManifest.Apps,
	}

	m.logger.Debug("Looking for manifest")
	haveManifest := false
	haveUserJson := false
	haveMigratorVersions := false

Scan:
	for _, f := range r.File {
		target, exists := targets[f.Name]
		if !exists {
			continue
		}

		m.logger.Debug("Decoding file", "name", f.Name)
		if err := decodeZipFile(f, target); err != nil {
			m.logger.Error("Failed to decode file", "name", f.Name, "error", err)
			continue
		}
		switch f.Name {
		case "manifest.json":
			// manifest takes precedence
			haveManifest = true
			break Scan
		case "user.json":
			haveUserJson = true
		case "migrator_versions.json":
			haveMigratorVersions = true
		}
	}

	if haveManifest {
		m.Manifest = manifest
	} else if haveMigratorVersions && haveUserJson {
		m.Manifest = legacyManifest
		m.Manifest.User = user.User
	} else {
		return nil, fmt.Errorf("the package should contain a valid manifest.json or both user.json and migrator_versions.json")
	}

	if m.Manifest == nil {
		return nil, fmt.Errorf("missing manifest")
	}

	return m, nil
}

// Option defines a configuration function for customizing the Migrator.
type Option func(*Migrator)

// WithFailOnError creates a Migrator that fails after the first error.
func WithFailOnError(fail bool) Option {
	return func(m *Migrator) {
		m.failOnError = fail
	}
}

// Register adds a new AppParser for a specific app and version.
func (m *Migrator) Register(parser AppParser) {
	if parser == nil {
		m.logger.Warn("ignored registration of nil parser")
		return
	}
	appID := parser.AppID()
	version := parser.Version()
	if m.registry == nil {
		m.registry = make(map[string]map[int]AppParser)
	}

	if m.registry[appID] == nil {
		m.registry[appID] = make(map[int]AppParser)
	}

	// Check for overwrites for the sake of debugging
	if _, exists := m.registry[appID][version]; exists {
		m.logger.Warn("overwriting existing parser registration", "app", appID, "version", version)
	}

	m.registry[appID][version] = parser
}

// Run does the migration.
func (m *Migrator) Run(ctx context.Context, r *zip.Reader) (*Report, error) {
	report := NewReport()
	m.logger.Debug("Running migration", "apps", m.Manifest.Apps)
	for _, f := range r.File {
		if err := ctx.Err(); err != nil {
			return report, err
		}

		if f.FileInfo().IsDir() {
			// We have nothing to do with directories for now
			report.ProcessedDirs++
			continue
		}

		// We do not expect symlinks to appear in the package
		mode := f.Mode()
		if mode&os.ModeSymlink != 0 {
			report.Skip("symlink", "")
			continue
		}

		// Split "appname/path/cards.json" -> ["appname", "path/cards.json"]
		normalizedPath := NormalizePath(f.Name)
		parts := strings.SplitN(normalizedPath, "/", 2)
		if len(parts) < 2 {
			// Skip metainfo in the root dir
			report.Skip("root_dir", "")
			continue
		}

		appID := parts[0]
		// cut the app name from the path
		subPath := parts[1]

		version := m.Manifest.Apps[appID]
		parser, exists := m.registry[appID][version]

		if !exists {
			// Skip apps we have no valid handler registered
			report.Skip("unregistered_app", appID)
			continue
		}

		appLogger := m.logger.With("app", appID, "file", subPath)
		appCtx := InjectLogger(ctx, appLogger)

		rc, err := f.Open()
		if err != nil {
			m.logger.Error("Error while opening file", "path", f.Name, "error", err)
			report.Skip("io_error", "")
			if m.failOnError {
				return report, err
			} else {
				continue
			}
		}
		if err := parser.HandleEntry(appCtx, subPath, rc); err != nil {
			rc.Close()
			report.Skip("parser_error", "")
			m.logger.Error("Error while processing file", "path", f.Name, "error", err)
			if m.failOnError {
				return report, err
			} else {
				continue
			}
		}
		rc.Close()
		report.ProcessedFiles++
	}
	return report, nil
}
