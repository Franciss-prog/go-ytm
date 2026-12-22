// Package ytm embeds repository-level files for the CLI (the changelog).
package ytm

import _ "embed"

// Changelog is the repository's CHANGELOG.md, embedded at build time.
//
//go:embed CHANGELOG.md
var Changelog string
