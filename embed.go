package nrcc

import "embed"

// FrontendFS is the embedded frontend bundle served by cmd/nrcc.
//
//go:embed frontend/dist
var FrontendFS embed.FS
