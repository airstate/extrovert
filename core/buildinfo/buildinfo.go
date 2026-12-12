// Package buildinfo reports which commit is running. `railway up` builds from an upload,
// not a git checkout, so the deploy job writes the SHA into commit.txt before uploading.
package buildinfo

import (
	_ "embed"
	"strings"
)

//go:embed commit.txt
var commit string

// Commit is the deployed git SHA, or "dev" for local builds.
func Commit() string { return strings.TrimSpace(commit) }
