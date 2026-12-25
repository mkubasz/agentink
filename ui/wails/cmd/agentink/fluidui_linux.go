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

// optionSlots is how many option buttons the detail pane has: a decision has 2 to 4.
const optionSlots = 4

// paneState is what the detail pane shows. Its properties are written only on the UI
// goroutine (through View.Post).
type paneState struct {
	title, body, status *fluidui.Property[string]
	optText             [optionSlots]*fluidui.Property[string]
	optShown            [optionSlots]*fluidui.Property[bool]
	optEnabled          [optionSlots]*fluidui.Property[bool]
}

func newPaneState() *paneState {
	p := &paneState{
		title:  fluidui.NewProperty("Select a question"),
		body:   fluidui.NewProperty(""),
		status: fluidui.NewProperty(""),
	}
	for i := range optionSlots {
		p.optText[i] = fluidui.NewProperty("")
		p.optShown[i] = fluidui.NewProperty(false)
		p.optEnabled[i] = fluidui.NewProperty(true)
	}
	return p
}

// show fills the pane from d; a question that cannot be answered here shows no buttons.
func (p *paneState) show(d questionDetail) {
	p.title.Set(d.Title)
	p.body.Set(d.Body)
	switch {
	case d.answerable():
		p.status.Set("Pick an option to answer")
	case d.Critical:
		p.status.Set("Critical: answer it from a stamp zone in the panel")
	default:
		p.status.Set("Answer this kind of question in the panel")
	}
	for i := range optionSlots {
		if d.answerable() && i < len(d.Options) {
			o := d.Options[i]
			label := o.Key + " — " + o.Label
			if o.Recommended {
				label += " (recommended)"
			}
			p.optText[i].Set(label)
			p.optShown[i].Set(true)
			p.optEnabled[i].Set(true)
			continue
		}
		p.optShown[i].Set(false)
	}
}

func (p *paneState) busy(on bool) {
	for i := range optionSlots {
		p.optEnabled[i].Set(!on)
	}
}

// inboxView builds the native inbox: a header line, the list of open questions (each
// row a button) and the detail pane of the selected one.
func inboxView(rows *fluidui.Property[[]inboxRow], summary *fluidui.Property[string], pane *paneState,
	open func(id string), answer func(slot int)) func() fluidui.Element {
	return func() fluidui.Element {
		buttons := make([]fluidui.Element, 0, optionSlots)
		for i := range optionSlots {
			buttons = append(buttons, fluidui.Button("").BindText(pane.optText[i]).
				BindVisible(pane.optShown[i]).BindEnabled(pane.optEnabled[i]).OnClick(func() { answer(i) }))
		}
		return fluidui.FlexColumn(
			fluidui.Text("").BindText(summary).FontSize(18).Weight(600),
			fluidui.ScrollArea(
				fluidui.List(rows, func(r inboxRow) fluidui.Element {
					return fluidui.FlexColumn(
						fluidui.Button(r.line()).OnClick(func() { open(r.QuestionID) }),
						fluidui.Text(r.Kind+" · "+r.QuestionID).Muted(),
					).Gap(2).Padding(4)
				}).Key(func(r inboxRow) string { return r.QuestionID }).Element,
			).Grow(1),
			fluidui.Text("").BindText(pane.title).FontSize(16).Weight(600),
			fluidui.ScrollArea(fluidui.Text("").BindText(pane.body)).Grow(1),
			fluidui.Text("").BindText(pane.status).Muted(),
			fluidui.FlexColumn(buttons...).Gap(6),
		).Padding(16).Gap(12)
	}
}

// openInboxWindow shows the hub's open questions in a native FluidUI window (no webview),
// refreshes them every few seconds until ctx ends, and answers an open, non-critical
// decision when one of its option buttons is pressed. Anything else is answered in the
// panel.
func openInboxWindow(ctx context.Context, app *application.App, hubURL string) {
	rows := fluidui.NewProperty([]inboxRow(nil))
	summary := fluidui.NewProperty("Loading the inbox…")
	pane := newPaneState()
	var (
		mu       sync.Mutex
		view     *window.View
		selected questionDetail
	)
	post := func(fn func()) {
		mu.Lock()
		v := view
		mu.Unlock()
		if v != nil {
			v.UI.Post(fn)
		}
	}
	client := http.DefaultClient
	open := func(id string) {
		go func() {
			c, cancel := context.WithTimeout(ctx, inboxFetchLimit)
			defer cancel()
			d, err := fetchQuestion(c, client, hubURL, id)
			post(func() {
				if err != nil {
					pane.status.Set("Could not read the question: " + err.Error())
					return
				}
				mu.Lock()
				selected = d
				mu.Unlock()
				pane.show(d)
			})
		}()
	}
	answer := func(slot int) {
		mu.Lock()
		d := selected
		mu.Unlock()
		if slot >= len(d.Options) {
			return
		}
		key := d.Options[slot].Key
		pane.busy(true)
		go func() {
			c, cancel := context.WithTimeout(ctx, inboxFetchLimit)
			defer cancel()
			err := postAnswer(c, client, hubURL, d, key)
			post(func() {
				pane.busy(false)
				if err != nil {
					pane.status.Set("Not sent: " + err.Error())
					return
				}
				pane.status.Set("Answered " + key)
				for i := range optionSlots {
					pane.optShown[i].Set(false)
				}
			})
			if err == nil {
				refreshNow(ctx, client, hubURL, rows, summary, post)
			}
		}()
	}
	app.Window.NewFluidUIWindow(application.FluidUIWindowOptions{
		Name: "inbox", Title: "AgentInk — Inbox (FluidUI)", Width: 560, Height: 760,
		Content: window.Content(inboxView(rows, summary, pane, open, answer), window.WithView(func(v *window.View) {
			mu.Lock()
			view = v
			mu.Unlock()
		})),
	})
	go pollInbox(ctx, client, hubURL, func(r []inboxRow, err error) {
		post(func() {
			if err == nil {
				rows.Set(r)
			}
			summary.Set(inboxSummary(r, err))
		})
	})
}

// refreshNow reads the inbox once, outside the poll cycle, so an answered question
// leaves the list at once.
func refreshNow(ctx context.Context, client *http.Client, base string, rows *fluidui.Property[[]inboxRow],
	summary *fluidui.Property[string], post func(func())) {
	c, cancel := context.WithTimeout(ctx, inboxFetchLimit)
	defer cancel()
	r, err := fetchInbox(c, client, base)
	post(func() {
		if err == nil {
			rows.Set(r)
		}
		summary.Set(inboxSummary(r, err))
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
