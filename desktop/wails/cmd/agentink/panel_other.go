//go:build !linux

package main

import "github.com/wailsapp/wails/v3/pkg/application"

// bindPanel points the window at the panel. macOS (WKWebView) and Windows (WebView2) need no
// WebView tuning; the Linux-only GTK adjustments live in panel_linux.go.
func bindPanel(window *application.WebviewWindow, _ *application.App, panel string, _ bool) {
	window.SetURL(panel)
}
