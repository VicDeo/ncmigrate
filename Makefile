-include .env

.DEFAULT_GOAL := help

# Show this help
help:
	@awk 'BEGIN { FS=":"; print "Usage:" } \
	/^[[:space:]]*#/ { sub(/^[[:space:]]*#[[:space:]]?/, "", $$0); desc=$$0; next } \
	/^[[:alnum:]_][[:alnum:]_.-]*:/ { target=$$1; printf "  %-12s %s\n", target, desc; desc=""; next } \
	{ desc="" }' $(firstword $(MAKEFILE_LIST))

# Perform static analysis on the code
vet:
	go vet ./...

# Run tests
test:
	go test ./...

# Build the application
build:
	go build -o ncmigrate ./cmd/migrate/main.go

# Run the application
run:
	go run ./cmd/migrate/main.go -in ./data/user.nextcloud_export.zip -mode local -out ./output -v

davtest:
	go run ./cmd/migrate/main.go -in ./data/user.nextcloud_export.zip -insecure -mode dav -v -dav-url '${DAV_URL}' -dav-user ${DAV_USER} -dav-password ${DAV_PASSWORD}

# Run all checks and build
all: vet test build

# Clean up build artifacts
clean:
	rm -f ncmigrate

.PHONY: help vet test build run all clean