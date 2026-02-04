package migration

import (
	"archive/zip"
	"encoding/json"
	"fmt"
)

// decodeZipFile parses zip file into a struct.
func decodeZipFile(f *zip.File, v any) error {
	rc, err := f.Open()
	if err != nil {
		return fmt.Errorf("IO error opening %s: %w", f.Name, err)
	}
	defer rc.Close()

	if err := json.NewDecoder(rc).Decode(v); err != nil {
		return fmt.Errorf("broken JSON in %s: %w", f.Name, err)
	}
	return nil
}
