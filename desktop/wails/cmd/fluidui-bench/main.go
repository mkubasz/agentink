// Command fluidui-bench is a benchmark fixture for ADR 0048: a native FluidUI window with a
// list of 200 rows, the same content as desktop/gpui/examples/native_inbox.rs. No hub, no
// webview. It prints the time from main to the first build of the view, once.
package main

import (
	"fmt"
	"log"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/fluidui"
	"github.com/wailsapp/wails/v3/pkg/fluidui/window"
)

const rows = 200

type row struct {
	ID    string
	Label string
	Sub   string
}

func main() {
	started := time.Now()
	data := make([]row, rows)
	for i := range data {
		mark := ""
		if i%10 == 0 {
			mark = "● "
		}
		data[i] = row{
			ID:    fmt.Sprintf("q-%04d", i),
			Label: fmt.Sprintf("%sproject-%d · Question title %d", mark, i%7, i),
			Sub:   fmt.Sprintf("choice · q-%04d", i),
		}
	}
	list := fluidui.NewProperty(data)
	summary := fluidui.NewProperty(fmt.Sprintf("%d open · %d critical", rows, rows/10))
	reported := false
	content := func() fluidui.Element {
		if !reported {
			reported = true
			fmt.Printf("first_render_ms=%d\n", time.Since(started).Milliseconds())
		}
		return fluidui.FlexColumn(
			fluidui.Text("").BindText(summary).FontSize(18).Weight(600),
			fluidui.ScrollArea(
				fluidui.List(list, func(r row) fluidui.Element {
					return fluidui.FlexColumn(
						fluidui.Text(r.Label).Weight(500),
						fluidui.Text(r.Sub).Muted(),
					).Gap(2).Padding(8)
				}).Key(func(r row) string { return r.ID }).Element,
			).Grow(1),
		).Padding(16).Gap(12)
	}
	app := application.New(application.Options{
		Name:  "fluidui-bench",
		Linux: application.LinuxOptions{ApplicationID: "com.aispiritlabs.agentink.fluidui-bench"},
	})
	app.Window.NewFluidUIWindow(application.FluidUIWindowOptions{
		Title: "fluidui-bench", Width: 560, Height: 640, Content: window.Content(content),
	})
	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
