//go:build !linux

package main

import (
	"encoding/json"
	"fmt"
	"strconv"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

type panelTarget interface {
	OnWindowEvent(events.WindowEventType, func(*application.WindowEvent))
	SetURL(string)
	HandleMessage(string)
	ExecJS(string)
}

type webviewPanelTarget struct {
	w *application.WebviewWindow
}

func (t webviewPanelTarget) OnWindowEvent(eventType events.WindowEventType, callback func(*application.WindowEvent)) {
	t.w.OnWindowEvent(eventType, callback)
}

func (t webviewPanelTarget) SetURL(url string) {
	t.w.SetURL(url)
}

func (t webviewPanelTarget) HandleMessage(message string) {
	t.w.HandleMessage(message)
}

func (t webviewPanelTarget) ExecJS(js string) {
	t.w.ExecJS(js)
}

// bindPanel points the window at the panel and announces the Wails shell to the
// loaded page on macOS (WKWebView) and Windows (WebView2).
func bindPanel(window *application.WebviewWindow, _ *application.App, panel string, _ bool) {
	bindPanelTarget(webviewPanelTarget{w: window}, panel)
}

func bindPanelTarget(target panelTarget, panel string) {
	quoted, err := json.Marshal(panel)
	if err != nil {
		quoted = []byte(strconv.Quote(panel))
	}

	script := fmt.Sprintf(
		"if (window.location.href.startsWith(%s)) { window.agentInkNative = 'wails'; document.documentElement.dataset.shell = 'wails'; }",
		quoted,
	)

	var readyOnce sync.Once

	onFinish := func(_ *application.WindowEvent) {
		readyOnce.Do(func() {
			// The panel is served without the Wails runtime bundle, which would
			// otherwise emit wails:runtime:ready; flush Wails' pendingJS queue
			// once before running scripts.
			target.HandleMessage("wails:runtime:ready")
		})

		target.ExecJS(script)
	}

	target.OnWindowEvent(events.Mac.WebViewDidFinishNavigation, onFinish)
	target.OnWindowEvent(events.Windows.WebViewNavigationCompleted, onFinish)
	target.SetURL(panel)
}
