//go:build windows || linux

package desktopapp

import (
	"testing"

	"github.com/ayangweb/EcoPaste/internal/desktopui"
	"github.com/ayangweb/EcoPaste/internal/settings"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestInitialPageOnLogin(t *testing.T) {
	for _, tc := range []struct {
		name                        string
		login, autoStart, minimize  bool
		panelEnv, settingsEnv, want string
	}{
		{"login minimized", true, true, true, "", "", ""},
		{"login visible", true, true, false, "", "", desktopui.PageSettings},
		{"manual launch", false, true, false, "", "", ""},
		{"disabled login item", true, false, false, "", "", ""},
		{"explicit panel", true, true, false, "1", "", desktopui.PageHistory},
		{"explicit settings", true, true, true, "", "1", desktopui.PageSettings},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("ECOPASTE_SHOW_ON_LAUNCH", tc.panelEnv)
			t.Setenv("ECOPASTE_SHOW_SETTINGS", tc.settingsEnv)
			r := runner{startup: settings.General{AutoStart: tc.autoStart, MinimizeOnLogin: tc.minimize}}
			var page string
			nsgotest.Start(t, func(cx *core.Scope) core.Node {
				page = r.initialPage(cx)
				return core.View{}
			}, nsgotest.Environment(core.Environment{LaunchedAtLogin: tc.login}))
			if page != tc.want {
				t.Fatalf("initial page = %q, want %q", page, tc.want)
			}
		})
	}
}
