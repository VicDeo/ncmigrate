package migration

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"sync"
	"testing"
)

type MockParser struct{}

func (m *MockParser) AppID() string { return "files" }
func (m *MockParser) Version() int  { return 1 }

func (m *MockParser) HandleEntry(ctx context.Context, path string, r io.Reader) error {
	return nil
}

type recordingParser struct {
	mu    sync.Mutex
	paths []string

	errOnPath map[string]error
}

func (p *recordingParser) AppID() string { return "files" }
func (p *recordingParser) Version() int  { return 1 }
func (p *recordingParser) HandleEntry(ctx context.Context, path string, r io.Reader) error {
	// Drain reader so the caller exercises real streaming.
	_, _ = io.Copy(io.Discard, r)

	p.mu.Lock()
	p.paths = append(p.paths, path)
	var err error
	if p.errOnPath != nil {
		err = p.errOnPath[path]
	}
	p.mu.Unlock()

	return err
}

func (p *recordingParser) Seen() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]string, len(p.paths))
	copy(out, p.paths)
	return out
}

func newZipReader(t *testing.T, entries func(zw *zip.Writer)) *zip.Reader {
	t.Helper()

	buf := new(bytes.Buffer)
	zw := zip.NewWriter(buf)
	entries(zw)
	if err := zw.Close(); err != nil {
		t.Fatalf("zip close: %v", err)
	}

	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatalf("zip new reader: %v", err)
	}
	return zr
}

func TestMigrator_Register_WithReader(t *testing.T) {
	// ZIP with manifest and one "files" entry so Run will invoke the registered parser
	zr := newZipReader(t, func(zw *zip.Writer) {
		f, _ := zw.Create("migrator_versions.json")
		f.Write([]byte(`{"files": 1}`))
		f2, _ := zw.Create("user.json")
		f2.Write([]byte(`{"uid": "fk"}`))
		entry, _ := zw.Create("files/v1/foo.txt")
		entry.Write([]byte("content"))
	})

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	m, err := NewMigrator(zr, logger)
	if err != nil {
		t.Fatalf("NewMigrator failed: %v", err)
	}

	p := &recordingParser{}
	m.Register(p)

	report, err := m.Run(context.Background(), zr)
	if err != nil {
		t.Fatalf("Run failed: %v", err)
	}
	if report.ProcessedFiles != 1 {
		t.Fatalf("ProcessedFiles: expected 1, got %d", report.ProcessedFiles)
	}
	seen := p.Seen()
	if len(seen) != 1 || seen[0] != "v1/foo.txt" {
		t.Fatalf("parser seen paths: expected [%q], got %v", "v1/foo.txt", seen)
	}
}

func TestNewMigrator_WithManifestJSON_TakesPrecedence(t *testing.T) {
	zr := newZipReader(t, func(zw *zip.Writer) {
		// Add manifest.json (should take precedence)
		f, _ := zw.Create("manifest.json")
		f.Write([]byte(`{"user":"alice","version":"27","apps":{"files":1}}`))

		// Also add legacy metadata; it must not override manifest.json
		f2, _ := zw.Create("migrator_versions.json")
		f2.Write([]byte(`{"files": 99}`))

		f3, _ := zw.Create("user.json")
		f3.Write([]byte(`{"uid": "legacy-user"}`))
	})

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	m, err := NewMigrator(zr, logger)
	if err != nil {
		t.Fatalf("NewMigrator failed: %v", err)
	}
	if m.Manifest == nil {
		t.Fatalf("expected manifest, got nil")
	}
	if m.Manifest.User != "alice" {
		t.Fatalf("expected manifest user %q, got %q", "alice", m.Manifest.User)
	}
	if got := m.Manifest.Apps["files"]; got != 1 {
		t.Fatalf("expected manifest apps[files]=1, got %d", got)
	}
}

func TestNewMigrator_LegacyFallback_WhenNoManifestJSON(t *testing.T) {
	zr := newZipReader(t, func(zw *zip.Writer) {
		f, _ := zw.Create("migrator_versions.json")
		f.Write([]byte(`{"files": 1}`))

		f2, _ := zw.Create("user.json")
		f2.Write([]byte(`{"uid": "bob"}`))
	})

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	m, err := NewMigrator(zr, logger)
	if err != nil {
		t.Fatalf("NewMigrator failed: %v", err)
	}
	if m.Manifest == nil {
		t.Fatalf("expected manifest, got nil")
	}
	if m.Manifest.User != "bob" {
		t.Fatalf("expected legacy user %q, got %q", "bob", m.Manifest.User)
	}
	if got := m.Manifest.Apps["files"]; got != 1 {
		t.Fatalf("expected legacy apps[files]=1, got %d", got)
	}
}

func TestNewMigrator_Errors_WhenMetadataMissing(t *testing.T) {
	zr := newZipReader(t, func(zw *zip.Writer) {
		// no manifest.json and missing one/both legacy files
		f, _ := zw.Create("user.json")
		f.Write([]byte(`{"uid": "bob"}`))
	})

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	_, err := NewMigrator(zr, logger)
	if err == nil {
		t.Fatalf("expected error, got nil")
	}
}

func TestMigrator_Run_TracksProcessedAndSkipped(t *testing.T) {
	zr := newZipReader(t, func(zw *zip.Writer) {
		// Needed for NewMigrator
		f, _ := zw.Create("manifest.json")
		f.Write([]byte(`{"user":"alice","version":"27","apps":{"files":1}}`))

		// Supported file (should be processed)
		sf, _ := zw.Create("files/v1/hello.txt")
		sf.Write([]byte("hello"))

		// Directory entry (should count as ProcessedDirs)
		dh := &zip.FileHeader{Name: "files/v1/"}
		dh.SetMode(os.ModeDir | 0o755)
		_, _ = zw.CreateHeader(dh)

		// Symlink entry (should be skipped)
		lh := &zip.FileHeader{Name: "files/v1/link"}
		lh.SetMode(os.ModeSymlink | 0o777)
		lf, _ := zw.CreateHeader(lh)
		lf.Write([]byte("ignored"))

		// Unsupported app (should be skipped + recorded)
		uf, _ := zw.Create("unknown/v1/a.txt")
		uf.Write([]byte("nope"))
	})

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	m, err := NewMigrator(zr, logger)
	if err != nil {
		t.Fatalf("NewMigrator failed: %v", err)
	}

	p := &recordingParser{}
	m.Register(p)

	report, err := m.Run(context.Background(), zr)
	if err != nil {
		t.Fatalf("Run failed: %v", err)
	}

	// hello.txt only; manifest.json is root and is skipped by design.
	if report.ProcessedFiles != 1 {
		t.Fatalf("ProcessedFiles: expected %d, got %d", 1, report.ProcessedFiles)
	}
	if report.ProcessedDirs != 1 {
		t.Fatalf("ProcessedDirs: expected %d, got %d", 1, report.ProcessedDirs)
	}
	if report.SkippedReasons["symlink"] != 1 {
		t.Fatalf("SkippedReasons[symlink]: expected %d, got %d", 1, report.SkippedReasons["symlink"])
	}
	if report.UnregisteredApps["unknown"] != 1 {
		t.Fatalf("UnsupportedApps[unknown]: expected %d, got %d", 1, report.UnregisteredApps["unknown"])
	}

	seen := p.Seen()
	if len(seen) != 1 || seen[0] != "v1/hello.txt" {
		t.Fatalf("parser seen paths: expected [%q], got %v", "v1/hello.txt", seen)
	}
}

func TestMigrator_Run_FailOnError_StopsImmediately(t *testing.T) {
	zr := newZipReader(t, func(zw *zip.Writer) {
		f, _ := zw.Create("manifest.json")
		f.Write([]byte(`{"user":"alice","version":"27","apps":{"files":1}}`))

		// Two supported files; the first one errors.
		f1, _ := zw.Create("files/v1/bad.txt")
		f1.Write([]byte("bad"))
		f2, _ := zw.Create("files/v1/good.txt")
		f2.Write([]byte("good"))
	})

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	m, err := NewMigrator(zr, logger, WithFailOnError(true))
	if err != nil {
		t.Fatalf("NewMigrator failed: %v", err)
	}

	wantErr := errors.New("boom")
	p := &recordingParser{
		errOnPath: map[string]error{
			"v1/bad.txt": wantErr,
		},
	}
	m.Register(p)

	report, err := m.Run(context.Background(), zr)
	if err == nil {
		t.Fatalf("expected error, got nil")
	}
	if !errors.Is(err, wantErr) {
		t.Fatalf("expected error %v, got %v", wantErr, err)
	}

	// It should stop after the first parser error; processed stays 0.
	if report.ProcessedFiles != 0 {
		t.Fatalf("ProcessedFiles: expected %d, got %d", 0, report.ProcessedFiles)
	}
	if report.SkippedReasons["parser_error"] != 1 {
		t.Fatalf("SkippedReasons[parser_error]: expected %d, got %d", 1, report.SkippedReasons["parser_error"])
	}

	seen := p.Seen()
	if len(seen) != 1 || seen[0] != "v1/bad.txt" {
		t.Fatalf("parser seen paths: expected [%q], got %v", "v1/bad.txt", seen)
	}
}

func TestMigrator_Run_ContinueOnError_ProcessesRemaining(t *testing.T) {
	zr := newZipReader(t, func(zw *zip.Writer) {
		f, _ := zw.Create("manifest.json")
		f.Write([]byte(`{"user":"alice","version":"27","apps":{"files":1}}`))

		// Two supported files; the first one errors.
		f1, _ := zw.Create("files/v1/bad.txt")
		f1.Write([]byte("bad"))
		f2, _ := zw.Create("files/v1/good.txt")
		f2.Write([]byte("good"))
	})

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	m, err := NewMigrator(zr, logger, WithFailOnError(false))
	if err != nil {
		t.Fatalf("NewMigrator failed: %v", err)
	}

	p := &recordingParser{
		errOnPath: map[string]error{
			"v1/bad.txt": errors.New("boom"),
		},
	}
	m.Register(p)

	report, err := m.Run(context.Background(), zr)
	if err != nil {
		t.Fatalf("expected nil error, got %v", err)
	}
	if report.ProcessedFiles != 1 {
		t.Fatalf("ProcessedFiles: expected %d, got %d", 1, report.ProcessedFiles)
	}
	if report.SkippedReasons["parser_error"] != 1 {
		t.Fatalf("SkippedReasons[parser_error]: expected %d, got %d", 1, report.SkippedReasons["parser_error"])
	}

	seen := p.Seen()
	// Order matters because ZIP is ordered; this ensures it continues after error.
	if len(seen) != 2 || seen[0] != "v1/bad.txt" || seen[1] != "v1/good.txt" {
		t.Fatalf("parser seen paths: expected [%q %q], got %v", "v1/bad.txt", "v1/good.txt", seen)
	}
}
