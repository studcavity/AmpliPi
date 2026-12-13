// Package web embeds the updater's page and its scripts; they hold no data until signed calls fetch it.
package web

import "embed"

// FS has index.html and static/.
//
//go:embed index.html static
var FS embed.FS
