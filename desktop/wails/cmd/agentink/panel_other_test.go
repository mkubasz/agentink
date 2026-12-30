//go:build !linux

package main

import (
	"slices"
	"strings"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

var _ panelTarget = webviewPanelTarget{}

type fakePanelTarget struct {
	handlers map[events.WindowEventType][]func(*application.WindowEvent)
	calls    []string
	scripts  []string
}

func newFakePanelTarget() *fakePanelTarget {
	return &fakePanelTarget{
		handlers: map[events.WindowEventType][]func(*application.WindowEvent){},
	}
}

func (f *fakePanelTarget) OnWindowEvent(eventType events.WindowEventType, callback func(*application.WindowEvent)) {
	f.handlers[eventType] = append(f.handlers[eventType], callback)
	f.calls = append(f.calls, "on:"+eventName(eventType))
}

func (f *fakePanelTarget) SetURL(url string) {
	f.calls = append(f.calls, "setURL:"+url)
}

func (f *fakePanelTarget) HandleMessage(message string) {
	f.calls = append(f.calls, "msg:"+message)
}

func (f *fakePanelTarget) ExecJS(js string) {
	f.calls = append(f.calls, "js")
	f.scripts = append(f.scripts, js)
}

func (f *fakePanelTarget) fire(eventType events.WindowEventType) {
	for _, fn := range f.handlers[eventType] {
		fn(nil)
	}
}

func eventName(eventType events.WindowEventType) string {
	switch eventType {
	case events.Mac.WebViewDidFinishNavigation:
		return "mac"
	case events.Windows.WebViewNavigationCompleted:
		return "windows"
	default:
		return "other"
	}
}

func TestBindPanelTarget(t *testing.T) {
	t.Parallel()

	const panelURL = "http://127.0.0.1:41234/"

	cases := []struct {
		name      string
		eventType events.WindowEventType
	}{
		{name: "mac", eventType: events.Mac.WebViewDidFinishNavigation},
		{name: "windows", eventType: events.Windows.WebViewNavigationCompleted},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			target := newFakePanelTarget()
			bindPanelTarget(target, panelURL)

			if len(target.handlers[events.Mac.WebViewDidFinishNavigation]) != 1 {
				t.Fatalf("mac navigation handler count = %d, want 1", len(target.handlers[events.Mac.WebViewDidFinishNavigation]))
			}

			if len(target.handlers[events.Windows.WebViewNavigationCompleted]) != 1 {
				t.Fatalf("windows navigation handler count = %d, want 1", len(target.handlers[events.Windows.WebViewNavigationCompleted]))
			}

			setURLIdx := slices.Index(target.calls, "setURL:"+panelURL)
			if setURLIdx != 2 {
				t.Fatalf("expected both event handlers registered before SetURL, calls = %v", target.calls)
			}

			// First navigation flushes runtime ready strictly before injecting the guarded shell script.
			target.calls = nil
			target.scripts = nil
			target.fire(tc.eventType)

			wantLoad1 := []string{"msg:wails:runtime:ready", "js"}
			if !slices.Equal(target.calls, wantLoad1) {
				t.Fatalf("load 1 calls = %v, want %v", target.calls, wantLoad1)
			}

			if len(target.scripts) != 1 {
				t.Fatalf("load 1 scripts = %d, want 1", len(target.scripts))
			}

			script := target.scripts[0]
			for _, fragment := range []string{
				`window.location.href.startsWith("http://127.0.0.1:41234/")`,
				`window.agentInkNative = 'wails'`,
				`document.documentElement.dataset.shell = 'wails'`,
			} {
				if !strings.Contains(script, fragment) {
					t.Fatalf("injected script %q missing %q", script, fragment)
				}
			}

			// Subsequent reload re-runs ExecJS without calling HandleMessage a second time.
			target.calls = nil
			target.scripts = nil
			target.fire(tc.eventType)

			wantLoad2 := []string{"js"}
			if !slices.Equal(target.calls, wantLoad2) {
				t.Fatalf("load 2 calls = %v, want %v", target.calls, wantLoad2)
			}

			if len(target.scripts) != 1 || target.scripts[0] != script {
				t.Fatalf("load 2 scripts = %v, want [%q]", target.scripts, script)
			}
		})
	}
}
