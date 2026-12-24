package main

import (
	"context"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/fluidui"
	"github.com/wailsapp/wails/v3/pkg/fluidui/window"
)

const (
	fluidUIEnv      = "WAILS_EXP_FLUIDUI"
	inboxRefresh    = 5 * time.Second
	inboxFetchLimit = 4 * time.Second
)

// fluidUIEnabled reports whether the experimental FluidUI window is wanted: the
// --fluidui flag, or WAILS_EXP_FLUIDUI=1 in the environment. Wails treats the variable
// as an opt-out for programs that use FluidUI, so the shell decides here and, when it
// is off, does not create the window at all.
func fluidUIEnabled(flagOn bool) bool {
	return flagOn || os.Getenv(fluidUIEnv) == "1"
}

// inboxView builds the native inbox: a header line and the list of open questions.
// rows and summary are written only on the UI goroutine (through View.Post).
func inboxView(rows *fluidui.Property[[]inboxRow], summary *fluidui.Property[string]) func() fluidui.Element {
	return func() fluidui.Element {
		return fluidui.FlexColumn(
			fluidui.Text("").BindText(summary).FontSize(18).Weight(600),
			fluidui.ScrollArea(
				fluidui.List(rows, func(r inboxRow) fluidui.Element {
					return fluidui.FlexColumn(
						fluidui.Text(r.line()).Weight(500),
						fluidui.Text(r.Kind+" · "+r.QuestionID).Muted(),
					).Gap(2).Padding(8)
				}).Key(func(r inboxRow) string { return r.QuestionID }).Element,
			).Grow(1),
		).Padding(16).Gap(12)
	}
}

// openInboxWindow shows the hub's open questions in a native FluidUI window (no webview)
// and refreshes them every few seconds until ctx ends. It is read-only: answering stays
// in the panel.
func openInboxWindow(ctx context.Context, app *application.App, hubURL string) {
	rows := fluidui.NewProperty([]inboxRow(nil))
	summary := fluidui.NewProperty("Loading the inbox…")
	var (
		mu   sync.Mutex
		view *window.View
	)
	app.Window.NewFluidUIWindow(application.FluidUIWindowOptions{
		Name: "inbox", Title: "AgentInk — Inbox (FluidUI)", Width: 560, Height: 640,
		Content: window.Content(inboxView(rows, summary), window.WithView(func(v *window.View) {
			mu.Lock()
			view = v
			mu.Unlock()
		})),
	})
	go pollInbox(ctx, http.DefaultClient, hubURL, func(r []inboxRow, err error) {
		mu.Lock()
		v := view
		mu.Unlock()
		if v == nil {
			return
		}
		v.UI.Post(func() {
			if err == nil {
				rows.Set(r)
			}
			summary.Set(inboxSummary(r, err))
		})
	})
}

// pollInbox fetches the inbox now and then every inboxRefresh, handing each result to
// publish, until ctx ends.
func pollInbox(ctx context.Context, client *http.Client, base string, publish func([]inboxRow, error)) {
	tick := time.NewTicker(inboxRefresh)
	defer tick.Stop()
	for {
		fetchCtx, cancel := context.WithTimeout(ctx, inboxFetchLimit)
		r, err := fetchInbox(fetchCtx, client, base)
		cancel()
		if ctx.Err() != nil {
			return
		}
		publish(r, err)
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
