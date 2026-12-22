package main

import (
	"errors"
	"flag"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"sync"
	"syscall"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

func main() {
	preview := flag.Bool("preview", false, "use a disposable hub profile")
	flag.Parse()
	if err := run(*preview); err != nil {
		log.Fatal(err)
	}
}

func run(preview bool) error {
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
		base := os.Getenv("XDG_DATA_HOME")
		if !filepath.IsAbs(base) {
			user, err := os.UserHomeDir()
			if err != nil {
				return err
			}
			base = filepath.Join(user, ".local", "share")
		}
		home = filepath.Join(base, "com.aispiritlabs.agentink.wails", "hub")
		if err := os.MkdirAll(home, 0o700); err != nil {
			return err
		}
	}
	h, err := startHub(filepath.Join(filepath.Dir(exe), "agentink-service"), home)
	finished := make(chan struct{})
	shutdown := sync.OnceFunc(func() {
		close(finished)
		if h != nil {
			h.close()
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
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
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
	var once sync.Once
	window.OnWindowEvent(events.Linux.WindowLoadFinished, func(_ *application.WindowEvent) {
		once.Do(func() {
			application.InvokeSync(func() {
				if !loadPanel(window.NativeWindow(), h.url) {
					log.Print("could not configure the Wails WebView")
					app.Quit()
				}
			})
		})
	})
	failure := make(chan error, 1)
	app.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(_ *application.ApplicationEvent) {
		go func() {
			select {
			case <-h.done:
				select {
				case <-finished:
					return
				default:
					failure <- errors.Join(errors.New("agentink-service exited unexpectedly"), h.err)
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
