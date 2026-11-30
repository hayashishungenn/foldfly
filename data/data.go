// Package data embeds the immutable JSON assets consumed by Go packages.
package data

import "embed"

// FS contains planes/*.json, i18n/*.json and future paper/material catalogs.
//
//go:embed planes/*.json i18n/*.json
var FS embed.FS
