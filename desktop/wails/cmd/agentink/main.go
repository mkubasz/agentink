package main

import (
	"context"
	"errors"
	"flag"
	"io/fs"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"sync"

	"github.com/mkubasz/agentink/desktop/shell/mcpdev"
	"github.com/mkubasz/agentink/desktop/shell/platform"
	"github.com/mkubasz/agentink/desktop/shell/supervisor"
	"github.com/mkubasz/agentink/desktop/shell/uiserver"
	pagesfonts "github.com/mkubasz/agentink/internal/pages/domain/fonts"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

func main() {
	preview := flag.Bool("preview", false, "use a disposable hub profile")
	fluid := flag.Bool("fluidui", false, "also open the experimental native FluidUI inbox window (or set WAILS_EXP_FLUIDUI=1)")
	mcp := flag.Bool("mcp", false, "run the Wails MCP server on loopback with a token; needs `just wails-mcp-build` (or set WAILS_MCP=1)")
	flag.Parse()
	info, err := mcpdev.Prepare(mcpdev.Wanted(*mcp, os.Getenv), mcpBuilt, os.Getenv, func(k, v string) { _ = os.Setenv(k, v) }, mcpdev.SystemRandom)
	if err != nil {
		log.Fatal(err)
	}
	if info.Enabled {
		log.Printf("MCP endpoint: %s", info.Endpoint)
		log.Printf("MCP bearer token: %s", info.Token)
	}
	if err := run(*preview, fluidUIEnabled(*fluid), info); err != nil {
		log.Fatal(err)
	}
}

func run(preview, fluid bool, mcp mcpdev.Info) error {
	plat := platform.Current()
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	title := "AgentInk — Wails"
	var home string
	if preview {
		title += " (temporary preview)"
		home, err = os.MkdirTemp("", "agentink-wails-")
		if err != nil {
			return err
		}
	} else {
		dir, err := plat.DataDir("com.aispiritlabs.agentink.wails")
		if err != nil {
			return err
		}
		home = filepath.Join(dir, "hub")
		if err := os.MkdirAll(home, 0o700); err != nil {
			return err
		}
	}
	h, err := supervisor.Start(plat, filepath.Join(filepath.Dir(exe), "agentinkd"+plat.ExeSuffix()), home, preview)
	panel := ""
	var proxy *mcpdev.PanelProxy
	var web *uiserver.Server
	if err == nil {
		// The shell, not the hub, serves the UI and proxies /v1 to the hub's web socket (INK-54).
		var uiFiles fs.FS
		if dir := os.Getenv("AGENTINK_UI_DIR"); dir != "" {
			uiFiles = os.DirFS(dir)
		}
		if web, err = uiserver.Start(context.Background(), uiserver.Options{HubSocket: h.Socket(), UI: uiFiles, Fonts: pagesfonts.FS}); err != nil {
			h.Close()
			h = nil
		}
	}
	if err == nil {
		panel = web.URL()
		if mcp.Enabled {
			// The MCP DOM tools need the page to reach the MCP port (see mcpproxy.go).
			if proxy, err = mcpdev.NewPanelProxy(panel, mcp.Origin); err == nil {
				panel = proxy.URL()
			}
		}
	}
	finished := make(chan struct{})
	shutdown := sync.OnceFunc(func() {
		close(finished)
		if proxy != nil {
			if closeErr := proxy.Close(); closeErr != nil {
				log.Print(closeErr)
			}
		}
		if web != nil {
			if closeErr := web.Close(); closeErr != nil {
				log.Print(closeErr)
			}
		}
		if h != nil {
			h.Close()
		}
		if preview {
			if removeErr := os.RemoveAll(home); removeErr != nil {
				log.Print(removeErr)
			}
		}
	})
	defer shutdown()
	if err != nil {
		return err
	}
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, plat.QuitSignals()...)
	defer signal.Stop(signals)
	app := application.New(application.Options{
		Name: "AgentInk", Linux: application.LinuxOptions{ApplicationID: "com.aispiritlabs.agentink.wails"},
		DisableDefaultSignalHandler: true,
		OnShutdown:                  shutdown,
	})
	window := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Name: "main", Title: title, URL: "about:blank",
		StartState: application.WindowStateMaximised,
	})
	if fluid {
		ctx, stop := context.WithCancel(context.Background())
		defer stop()
		app.OnShutdown(stop)
		openInboxWindow(ctx, app, panel)
	}
	bindPanel(window, app, panel, mcp.Enabled)
	failure := make(chan error, 1)
	app.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(_ *application.ApplicationEvent) {
		go func() {
			select {
			case <-h.Done():
				select {
				case <-finished:
					return
				default:
					failure <- errors.Join(errors.New("agentinkd exited unexpectedly"), h.Err())
				}
			case <-signals:
			case <-finished:
				return
			}
			app.Quit()
		}()
	})
	if err := app.Run(); err != nil {
		return err
	}
	select {
	case err := <-failure:
		return err
	default:
		return nil
	}
}
