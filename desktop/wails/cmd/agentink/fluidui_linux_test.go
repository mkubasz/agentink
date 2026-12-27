package main

import "testing"

func TestFluidUIEnabledByFlagOrEnvironment(t *testing.T) {
	t.Setenv("WAILS_EXP_FLUIDUI", "")
	if fluidUIEnabled(false) {
		t.Fatal("off by default")
	}
	if !fluidUIEnabled(true) {
		t.Fatal("--fluidui must enable it")
	}
	t.Setenv("WAILS_EXP_FLUIDUI", "1")
	if !fluidUIEnabled(false) {
		t.Fatal("WAILS_EXP_FLUIDUI=1 must enable it")
	}
	t.Setenv("WAILS_EXP_FLUIDUI", "0")
	if fluidUIEnabled(false) {
		t.Fatal("WAILS_EXP_FLUIDUI=0 must keep it off")
	}
}
