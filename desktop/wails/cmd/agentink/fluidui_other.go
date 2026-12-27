//go:build !linux

package main

import (
	"context"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// fluidUIEnabled is always false off Linux: the FluidUI experiment is GTK only.
func fluidUIEnabled(bool) bool { return false }

// openInboxWindow does nothing off Linux.
func openInboxWindow(context.Context, *application.App, string) {}
