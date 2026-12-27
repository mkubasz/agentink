package main

import (
	"log"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

// bindPanel loads the panel into the window once WebKitGTK finished its first (blank) load, then
// tunes the WebView through GTK (webkit_linux.go).
func bindPanel(window *application.WebviewWindow, app *application.App, panel string, mcpEnabled bool) {
	var once sync.Once

	window.OnWindowEvent(events.Linux.WindowLoadFinished, func(_ *application.WindowEvent) {
		once.Do(func() {
			application.InvokeSync(func() {
				if !loadPanel(window.NativeWindow(), panel) {
					log.Print("could not configure the Wails WebView")
					app.Quit()
				}
			})

			if mcpEnabled {
				// The panel is a remote page without the Wails runtime, which would announce itself
				// with wails:runtime:ready; until then ExecJS queues scripts and every MCP DOM tool
				// times out. Announce it here, after the page is configured (mcpdev).
				window.HandleMessage("wails:runtime:ready")
			}
		})
	})
}
