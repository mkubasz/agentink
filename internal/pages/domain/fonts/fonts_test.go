package fonts_test

import (
	"testing"

	"github.com/mkubasz/agentink/internal/pages/domain/fonts"
)

func TestFS_EmbedsThemeFontsAndLicenses(t *testing.T) {
	t.Parallel()

	want := []string{
		"Vollkorn-Variable.ttf",
		"Nunito-Variable.ttf",
		"Caveat-Variable.ttf",
		"OFL-Vollkorn.txt",
		"OFL-Nunito.txt",
		"OFL-Caveat.txt",
	}

	for _, name := range want {
		data, err := fonts.FS.ReadFile(name)
		if err != nil || len(data) == 0 {
			t.Errorf("fonts.FS.ReadFile(%q): len=%d err=%v", name, len(data), err)
		}
	}
}
