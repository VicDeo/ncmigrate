package main

import (
	"archive/zip"
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/vicdeo/ncmigrate/pkg/migration"

	files "github.com/vicdeo/ncmigrate/pkg/apps/files/v1"

	dummyStorage "github.com/vicdeo/ncmigrate/pkg/storage/dummy"
	localStorage "github.com/vicdeo/ncmigrate/pkg/storage/local"
	webdavStorage "github.com/vicdeo/ncmigrate/pkg/storage/webdav"
)

const (
	ExitErrBadCmdLineOpts = iota + 1
	ExitErrZip
	ExitErrManifest
	ExitErrApp
	ExitErrIO
	ExitErrStorage
)

func main() {
	var logLevel slog.Level
	var storage migration.Storage

	zipPath := flag.String("in", "./data/user.nextcloud_export.zip", "Path to the Nextcloud export ZIP")
	mode := flag.String("mode", "dummy", "Migration target: dummy/local/dav")
	extractDir := flag.String("out", "./output", "Directory to extract files to")
	verbose := flag.Bool("v", false, "Enable debug logging")
	davURL := flag.String("dav-url", "", "WebDAV server URL")
	davUser := flag.String("dav-user", "", "WebDAV server user")
	davPassword := flag.String("dav-password", "", "WebDAV server password")

	insecure := flag.Bool("insecure", false, "Skip TLS verification")

	flag.Parse()

	// Prepare logger
	if *verbose {
		logLevel = slog.LevelDebug
	} else {
		logLevel = slog.LevelInfo
	}
	handler := slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{
		Level: logLevel,
	})
	logger := slog.New(handler)

	// Open the ZIP archive
	reader, err := zip.OpenReader(*zipPath)
	if err != nil {
		logger.Error("Failed to open zip archive", "path", *zipPath, "error", err)
		os.Exit(ExitErrZip)
	}
	defer reader.Close()

	// Initialize the Migrator
	migrator, err := migration.NewMigrator(&reader.Reader, logger)
	if err != nil {
		logger.Error("Broken or missing manifest", "path", *zipPath, "error", err)
		os.Exit(ExitErrManifest)
	}

	switch *mode {
	case "dummy":
		storage = dummyStorage.New()
	case "local":
		storage = localStorage.New(*extractDir)
	case "dav":
		errorCount := 0

		if *davURL == "" {
			errorCount++
			logger.Error("-dav-url is required when -mode=dav")
		}
		if *davUser == "" {
			errorCount++
			logger.Error("-dav-user is required when -mode=dav")
		}
		if *davPassword == "" {
			errorCount++
			logger.Error("-dav-password is required when -mode=dav")
		}
		if errorCount > 0 {
			os.Exit(ExitErrBadCmdLineOpts)
		}

		davStorage := webdavStorage.New(*davURL, *davUser, *davPassword, "/")
		if *insecure {
			davStorage.AllowInsecure()
		}
		if *verbose {
			davStorage.WithDebug()
		}
		storage = davStorage
	default:
		logger.Error("-mode should be one of: dummy, local, dav")
		os.Exit(ExitErrBadCmdLineOpts)
	}

	filesParser := files.NewParser(storage)

	// Register AppParser
	migrator.Register(filesParser)

	fmt.Println("Starting migration...")
	fmt.Printf("User: %s (NC v%s)\n", migrator.Manifest.User, migrator.Manifest.Version)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Check the storage health
	if err := storage.Ping(ctx); err != nil {
		logger.Error("Failed to ping the storage", "error", err)
		os.Exit(ExitErrStorage)
	}

	// Run the migration
	// The parsers registered will now handle their respective files
	report, err := migrator.Run(ctx, &reader.Reader)
	if err != nil {
		logger.Error("Migration failed", "error", err)

		fmt.Println(report)
		os.Exit(ExitErrIO)
	}

	fmt.Println("Migration completed successfully!")
	fmt.Println(report)
}
