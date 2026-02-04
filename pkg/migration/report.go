package migration

import (
	"fmt"
	"strings"
)

// Report contains migration report.
type Report struct {
	ProcessedFiles   int
	ProcessedDirs    int
	SkippedFiles     int
	SkippedReasons   map[string]int
	UnregisteredApps map[string]int
}

// NewReport produces a new migration report.
func NewReport() *Report {
	return &Report{
		ProcessedFiles:   0,
		ProcessedDirs:    0,
		SkippedFiles:     0,
		SkippedReasons:   make(map[string]int),
		UnregisteredApps: make(map[string]int),
	}
}

// Skip increments the skipped files counter and the counter for the given reason.
// If appID is not empty and the reason is "unregistered_app", it increments the unregistered apps counter for the given appID.
func (r *Report) Skip(reason, appID string) {
	r.SkippedFiles++
	r.SkippedReasons[reason]++
	if appID != "" && reason == "unregistered_app" {
		r.UnregisteredApps[appID]++
	}
}

// String returns a human-readable representation of the report.
func (r *Report) String() string {
	b := strings.Builder{}
	fmt.Fprintf(&b, "%-16s %d\n", "Dirs processed:", r.ProcessedDirs)
	fmt.Fprintf(&b, "%-16s %d\n", "Files processed:", r.ProcessedFiles)
	fmt.Fprintf(&b, "%-16s %d\n", "Files skipped:", r.SkippedFiles)
	b.WriteString("Skipped files by reason:\n")
	for reason, count := range r.SkippedReasons {
		fmt.Fprintf(&b, " - %-8s %d\n", reason, count)
	}
	b.WriteString("Unregistered apps files count:\n")
	for app, count := range r.UnregisteredApps {
		fmt.Fprintf(&b, " - %-8s %d\n", app, count)
	}

	return b.String()
}
