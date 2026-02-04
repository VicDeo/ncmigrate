package migration

// Manifest represents the package metadata.
type Manifest struct {
	// User is the unique identifier of the Nextcloud user.
	User string `json:"user"`
	// Version is the source NC version as specified in the package.
	Version string `json:"version"`
	// Apps maps the App ID to its detected version from the archive.
	Apps map[string]int `json:"apps"`
}

// User is a legacy user. If package doesn't contain the single manifest
// we use this to produce a synthetic one.
type User struct {
	User string `json:"uid"`
}
