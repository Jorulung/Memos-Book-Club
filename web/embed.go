// Package assets embeds the templates and static files.
package assets

import "embed"

//go:embed all:templates
var Templates embed.FS

//go:embed all:static
var Static embed.FS
