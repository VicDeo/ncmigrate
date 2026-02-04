package local

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/vicdeo/ncmigrate/pkg/migration"
)

// Store is the local filesystem Storage implementation.
type Store struct {
	rootDir string
}

// New creates a new local filesystem Storage.
func New(rootDir string) *Store {
	return &Store{rootDir: rootDir}
}

// Ping checks if the storage is reachable.
func (s *Store) Ping(ctx context.Context) error {
	err := os.MkdirAll(s.rootDir, 0755)
	if err != nil {
		return fmt.Errorf("failed to ensure root directory exists: %w", err)
	}

	testFile := filepath.Join(s.rootDir, ".ncmigrate_ping")
	if err := os.WriteFile(testFile, []byte("ok"), 0644); err != nil {
		return fmt.Errorf("directory exists but is not writable: %w", err)
	}

	_ = os.Remove(testFile)

	return nil
}

// Save stores the file to the local disk.
func (s *Store) Save(ctx context.Context, path string, r io.Reader) error {
	logger := migration.ExtractLogger(ctx)

	fullPath, err := safeJoin(s.rootDir, path)
	if err != nil {
		logger.Error("Incorrect or harmful destination path", "error", err)
		return err
	}

	dir := filepath.Dir(fullPath)

	if err := os.MkdirAll(dir, 0755); err != nil {
		logger.Error("Unable to create directory", "path", dir, "error", err)
		return fmt.Errorf("mkdir failed: %w", err)
	}

	tmpFile, err := os.CreateTemp(dir, ".tmp-migrating-*")
	if err != nil {
		logger.Error("Failed to create temp file", "path", dir, "error", err)
		return fmt.Errorf("failed to create temp file: %w", err)
	}

	// Cleanup if we exit early before the rename.
	tmpName := tmpFile.Name()
	defer func() {
		tmpFile.Close()
		if err != nil {
			os.Remove(tmpName)
		}
	}()

	if _, err = io.Copy(tmpFile, r); err != nil {
		logger.Error("Failed to copy file", "path", tmpName, "error", err)
		return fmt.Errorf("copy failed: %w", err)
	}

	if err = tmpFile.Sync(); err != nil {
		return fmt.Errorf("sync failed: %w", err)
	}

	if err = tmpFile.Close(); err != nil {
		return fmt.Errorf("close failed: %w", err)
	}

	logger.Debug("Moving tmp file to the target location", "target", fullPath)
	if err = os.Rename(tmpName, fullPath); err != nil {
		return fmt.Errorf("rename failed: %w", err)
	}

	return nil
}

// safeJoin converts a ZIP entry name into a safe path under baseDir.
func safeJoin(baseDir, zipName string) (string, error) {
	baseAbs, err := filepath.Abs(baseDir)
	if err != nil {
		return "", err
	}

	relPath := migration.NormalizePath(zipName)
	if relPath == "" {
		return "", fmt.Errorf("invalid zip path: %q", zipName)
	}

	osPath := filepath.FromSlash(relPath)
	// Block Windows drive/UNC sneaking in via rel (harmless on Linux, important cross-platform).
	if v := filepath.VolumeName(osPath); v != "" {
		return "", fmt.Errorf("invalid zip path volume %q: %q", v, zipName)
	}

	// Convert to OS path and join.
	dst := filepath.Join(baseAbs, osPath)

	// Ensure dst is within baseAbs.
	relToBase, err := filepath.Rel(baseAbs, dst)
	if err != nil {
		return "", err
	}
	if relToBase == ".." || strings.HasPrefix(relToBase, ".."+string(os.PathSeparator)) {
		return "", fmt.Errorf("path traversal attempt: %q", zipName)
	}

	return dst, nil
}
