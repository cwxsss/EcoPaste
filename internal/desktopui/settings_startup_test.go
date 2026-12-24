package desktopui

import (
	"testing"
	"time"

	"github.com/ayangweb/EcoPaste/internal/i18n"
	"github.com/ayangweb/EcoPaste/internal/presentation"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestGeneralSettingsAutoMinimizeDefaultsOnAndFollowsLoginStartup(t *testing.T) {
	type change struct {
		path string
		on   bool
	}
	applyCalls := make(chan change, 1)
	settingsModel := &fakeSettings{values: presentation.SettingsValues{
		Theme: "auto", Language: "en-US", AutoStart: false, MinimizeOnLogin: true,
	}}
	settingsModel.applyFn = func(path string, value any) { applyCalls <- change{path, value == true} }
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return SettingsWindow(Model{Settings: settingsModel, Version: "2.0.0"})(cx)
	}, nsgotest.Idiom(core.IdiomDesktop), nsgotest.Size(480, 900))

	app.WaitFor("text:"+i18n.T(i18n.SettingsMinimizeOnLogin), 2*time.Second)
	minimize := app.WaitFor("id:settings-general-minimizeOnLogin", 2*time.Second)
	if !minimize.Props.Checked {
		t.Fatal("automatic minimize should default to enabled")
	}
	if !minimize.Props.Disabled {
		t.Fatal("automatic minimize should be disabled when login startup is disabled")
	}

	toggle := func(key string, on bool) {
		t.Helper()
		app.Press("id:settings-general-" + key)
		select {
		case got := <-applyCalls:
			if got != (change{"general." + key, on}) {
				t.Fatalf("unexpected change for %s: %+v", key, got)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("no change received for %s", key)
		}
	}
	toggle("autoStart", true)
	app.WaitUntil(2*time.Second, func() bool {
		return !app.WaitFor("id:settings-general-minimizeOnLogin", 2*time.Second).Props.Disabled
	})
	toggle("minimizeOnLogin", false)
	if minimize := app.WaitFor("id:settings-general-minimizeOnLogin", 2*time.Second); minimize.Props.Checked {
		t.Fatal("automatic minimize should reflect the disabled state after it is switched off")
	}

	toggle("autoStart", false)
	app.WaitUntil(2*time.Second, func() bool {
		minimize := app.WaitFor("id:settings-general-minimizeOnLogin", 2*time.Second)
		return minimize.Props.Disabled && !minimize.Props.Checked
	})
}
