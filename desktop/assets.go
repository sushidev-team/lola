package desktop

import "embed"

//go:embed all:frontend/dist
var Assets embed.FS

// trayIcon includes the runner and flowing hair, rasterized at 4x for Retina.
// Native template rendering matches the actual menu bar's foreground contrast.
//
//go:embed build/trayicon.png
var TrayIcon []byte
