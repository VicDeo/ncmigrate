package webdav

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"path"
	"strings"

	"github.com/studio-b12/gowebdav"
	"github.com/vicdeo/ncmigrate/pkg/migration"
)

// Simple debug wrapper
type debugTransport struct {
	base   http.RoundTripper
	logger *slog.Logger
}

func (t *debugTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	t.logger.Debug("webdav request", "method", req.Method, "url", req.URL.String())
	return t.base.RoundTrip(req)
}

// Store is the WebDAV filesystem Storage implementation.
type Store struct {
	client        *gowebdav.Client
	rootDir       string
	baseTransport http.RoundTripper
	debug         bool
}

// New creates a new webdav storage.
// uri is the WebDAV server URI, e.g. "https://example.com/webdav"
// user is the WebDAV server username
// password is the WebDAV server password
// rootDir is the root directory to store the files in, e.g. "/"
func New(uri, user, password, rootDir string) *Store {
	if !strings.HasSuffix(uri, "/") {
		uri += "/"
	}
	client := gowebdav.NewClient(uri, user, password)

	s := &Store{
		client:        client,
		rootDir:       rootDir,
		baseTransport: http.DefaultTransport,
	}
	s.applyTransport()
	return s
}

func (s *Store) WithDebug() {
	s.debug = true
	s.applyTransport()
}

// Ping checks if the storage is reachable.
func (s *Store) Ping(ctx context.Context) error {
	if err := s.client.Connect(); err != nil {
		return mapDavError(err)
	}
	if _, err := s.client.ReadDir(s.rootDir); err != nil {
		return mapDavError(err)
	}

	canaryPath := path.Join(s.rootDir, ".ncmigrate_ping")
	if err := s.client.Write(canaryPath, []byte("ok"), 0644); err != nil {
		return mapDavError(err)
	}
	if err := s.client.Remove(canaryPath); err != nil {
		// non-critical but we want to be on a safe side
		return mapDavError(err)
	}
	return nil
}

// Save stores the file to the remote storage.
func (s *Store) Save(ctx context.Context, pathStr string, r io.Reader) error {
	logger := migration.ExtractLogger(ctx)
	fullPath, err := safeJoin(s.rootDir, pathStr)
	if err != nil {
		logger.Error("Incorrect or harmful destination path", "error", err)
		return err
	}
	logger.Debug("webdav storage reached", "fullPath", fullPath, "pathStr", pathStr)

	select {
	case <-ctx.Done():
		return ctx.Err()
	default:
	}

	dir := path.Dir(fullPath)
	if dir != "." && dir != "/" {
		if err := s.ensureDir(dir, logger); err != nil {
			return err
		}
	}

	err = s.client.WriteStream(fullPath, r, 0644)
	if err != nil {
		return fmt.Errorf("webdav upload failed: %w", err)
	}

	return nil
}

func (s *Store) ensureDir(pathStr string, logger *slog.Logger) error {
	currentPath := strings.Builder{}
	currentPath.WriteString(strings.Trim(s.rootDir, "/"))
	for part := range strings.SplitSeq(pathStr, "/") {
		if part == "" || part == "." {
			continue
		}
		currentPath.WriteString("/" + part)
		trimmedPath := strings.Trim(currentPath.String(), "/")

		// Check if the directory exists
		info, err := s.client.Stat(trimmedPath)
		if err == nil && info.IsDir() {
			continue
		}

		// Try to create it
		logger.Debug("webdav storage: create dir", "dirName", trimmedPath)
		err = s.client.Mkdir(trimmedPath, 0755)
		if err != nil {
			// In some servers, Mkdir might fail if it already exists (race condition)
			// Double check if it's actually missing
			logger.Error("Failed to create directory", "error", err)
			if _, statErr := s.client.Stat(trimmedPath); statErr != nil {
				return fmt.Errorf("failed to create webdav dir %s: %w", trimmedPath, err)
			}
		}
	}
	return nil
}

// AllowInsecure should NOT be used in the production environment.
// It disables TLS verification for the connection.
func (s *Store) AllowInsecure() {
	base := http.DefaultTransport
	if t, ok := base.(*http.Transport); ok {
		clone := t.Clone()
		if clone.TLSClientConfig == nil {
			clone.TLSClientConfig = &tls.Config{}
		}
		clone.TLSClientConfig.InsecureSkipVerify = true
		s.baseTransport = clone
	} else {
		// Fallback: construct a transport (less ideal, but keeps things compiling)
		s.baseTransport = &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
		}
	}
	s.applyTransport()
}

func (s *Store) applyTransport() {
	transport := s.baseTransport
	if s.debug {
		transport = &debugTransport{
			base:   transport,
			logger: slog.Default(),
		}
	}

	s.client.SetTransport(transport)
}

// safeJoin resolves pathStr under rootDir and returns an error if the result
// would escape rootDir (path traversal). WebDAV paths use forward slashes.
func safeJoin(rootDir, pathStr string) (string, error) {
	normalized := migration.NormalizePath(pathStr)
	// Treat root as absolute and clean (e.g. "/" or "/webdav")
	base := path.Clean("/" + migration.NormalizePath(rootDir))
	if base == "." {
		base = "/"
	}
	full := path.Clean(path.Join(base, normalized))
	// Ensure full is under base: same prefix segments, no escape via ".."
	if base == "/" {
		// Root "/" allows any path under it (full is already cleaned and absolute)
		if !strings.HasPrefix(full, "/") {
			return "", fmt.Errorf("path traversal attempt: %q", pathStr)
		}
		return full, nil
	}
	baseSegs := strings.Split(base, "/")
	fullSegs := strings.Split(full, "/")
	if len(fullSegs) < len(baseSegs) {
		return "", fmt.Errorf("path traversal attempt: %q", pathStr)
	}
	for i := range baseSegs {
		if fullSegs[i] != baseSegs[i] {
			return "", fmt.Errorf("path traversal attempt: %q", pathStr)
		}
	}
	return full, nil
}

func mapDavError(err error) error {
	// extract the HTTP status from gowebdav errors (StatusError, including when wrapped in os.PathError).
	code := 0
	var se gowebdav.StatusError
	if errors.As(err, &se) {
		code = se.Status
	}

	switch code {
	case 401:
		return fmt.Errorf("webdav: authentication failed: check username and password")
	case 403:
		return fmt.Errorf("webdav: permission denied: no access to this space")
	case 404:
		return fmt.Errorf("webdav: space not found (404): URL may need a path suffix (e.g. /files) or the space is not initialized")
	case 409:
		return fmt.Errorf("webdav: conflict (409): path or backend error")
	case 500, 502, 503, 507:
		return fmt.Errorf("webdav: server error (%d): backend down or out of space", code)
	}

	return fmt.Errorf("webdav connection check failed: %w", err)
}
