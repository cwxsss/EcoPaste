package desktopui

import (
	"errors"
	"testing"
	"time"

	"github.com/ayangweb/EcoPaste/internal/i18n"
	"github.com/ayangweb/EcoPaste/internal/presentation"
	"github.com/ayangweb/EcoPaste/internal/sourceapp"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func waitRuleCheckbox(t *testing.T, app *nsgotest.App, id string, checked, disabled bool) {
	t.Helper()
	app.WaitUntil(2*time.Second, func() bool {
		views := app.Query("id:" + id)
		if len(views) != 1 {
			return false
		}
		return views[0].Props.Checked == checked && views[0].Props.Disabled == disabled
	})
}

func TestSettingsSourceAppsRulesPopoverCombinesRules(t *testing.T) {
	settingsModel := &fakeSettings{values: presentation.SettingsValues{
		Sort: "updatedAtDesc", Retention: "forever",
		Apps: []presentation.SettingsApp{
			{ID: `C:\Apps\Notepad.exe`, Name: "Notepad", IconPath: writePanelFileIcon(t), Mode: sourceapp.ModeBlockCapture},
			{ID: `C:\Apps\Terminal.exe`, Name: "Terminal", Mode: sourceapp.ModeAllowed},
		},
	}}
	applied := make(chan presentation.SettingsAppSelection, 8)
	settingsModel.applyFn = func(path string, value any) {
		if path != presentation.SourceAppModePath {
			return
		}
		selection, ok := value.(presentation.SettingsAppSelection)
		if !ok {
			return
		}
		applied <- selection
	}
	var app *nsgotest.App
	model := Model{Settings: settingsModel, Version: "2.0.0"}
	model.Post = func(fn func()) { app.Post(fn) }
	app = nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return SettingsWindow(model)(cx)
	}, nsgotest.Idiom(core.IdiomDesktop), nsgotest.Size(480, 900))

	app.Press("id:settings-tab-clipboard")
	app.WaitFor("text:"+i18n.T(i18n.SettingsAppsSection), 2*time.Second)
	revealSettingsInfo(t, app, "settings-info-apps", i18n.T(i18n.SettingsAppsIntroWindows))
	app.WaitFor("text:Notepad", 2*time.Second)
	app.WaitFor("text:Terminal", 2*time.Second)
	assertNoIconBackdrop(t, app.WaitFor(`id:settings-source-icon-C:\Apps\Notepad.exe`, 2*time.Second))

	app.Press("id:settings-app-rules-0")
	waitRuleCheckbox(t, app, "settings-app-rule-0-blockCapture", true, false)
	waitRuleCheckbox(t, app, "settings-app-rule-0-copyPlain", false, true)
	waitRuleCheckbox(t, app, "settings-app-rule-0-skipSensitive", false, true)
	app.WaitFor("text:"+i18n.T(i18n.SettingsAppRuleCaptureConflict), 2*time.Second)

	app.Press("id:settings-app-rule-0-blockCapture")
	app.WaitFor("id:settings-app-rules-0 >> text:"+i18n.T(i18n.SettingsAppModeAllowed), 2*time.Second)
	waitRuleCheckbox(t, app, "settings-app-rule-0-copyPlain", false, false)
	app.WaitFor("text:"+i18n.T(i18n.SettingsAppRulePopoverHelp), 2*time.Second)

	app.Press("id:settings-app-rule-0-copyPlain")
	waitRuleCheckbox(t, app, "settings-app-rule-0-copyPlain", true, false)
	app.WaitFor("id:settings-app-rules-0 >> text:"+i18n.T(i18n.SettingsAppModeCopyPlain), 2*time.Second)

	app.Press("id:settings-app-rule-0-pastePlain")
	wantSummary := i18n.Tf(i18n.SettingsAppRuleCount, 2)
	app.WaitFor("id:settings-app-rules-0 >> text:"+wantSummary, 2*time.Second)

	want := []sourceapp.Mode{sourceapp.ModeAllowed, sourceapp.ModeCopyPlain, sourceapp.ModeCopyPlain | sourceapp.ModePastePlain}
	app.WaitUntil(2*time.Second, func() bool { return len(applied) >= len(want) })
	for i, mode := range want {
		selection := <-applied
		if selection.ID != `C:\Apps\Notepad.exe` || selection.Name != "Notepad" || selection.Mode != mode {
			t.Fatalf("selection %d = %+v, want Notepad mode %v", i, selection, mode)
		}
	}
	if len(applied) != 0 {
		t.Fatalf("unexpected extra selections: %d", len(applied))
	}
	for _, path := range settingsModel.applied {
		if path != presentation.SourceAppModePath {
			t.Fatalf("unexpected applied path %q", path)
		}
	}
}

func TestSourceAppEditPreservesLoadedSnapshot(t *testing.T) {
	initial := presentation.SettingsValues{Apps: []presentation.SettingsApp{
		{ID: "editor", Mode: sourceapp.ModeAllowed},
	}}
	next := applySettingValue(initial, presentation.SourceAppModePath,
		presentation.SettingsAppSelection{ID: "editor", Mode: sourceapp.ModeCopyPlain})
	if next.Apps[0].Mode != sourceapp.ModeCopyPlain || initial.Apps[0].Mode != sourceapp.ModeAllowed {
		t.Fatal("editing the UI must not change the loaded snapshot before the save succeeds")
	}
}

type delayedRuleSettings struct {
	*fakeSettings
	started chan sourceapp.Mode
	result  chan error
}

func (m *delayedRuleSettings) Apply(path string, value any) error {
	if path != presentation.SourceAppModePath {
		return errors.New("unexpected setting")
	}
	m.started <- value.(presentation.SettingsAppSelection).Mode
	return <-m.result
}

func TestSourceAppRulesKeepClickOrderAndRollbackFailedSave(t *testing.T) {
	m := &delayedRuleSettings{
		fakeSettings: &fakeSettings{values: presentation.SettingsValues{
			Apps: []presentation.SettingsApp{{ID: "editor", Name: "Editor", Mode: sourceapp.ModeAllowed}},
		}},
		started: make(chan sourceapp.Mode, 3),
		result:  make(chan error, 3),
	}
	defer close(m.result)
	app := nsgotest.Start(t, SettingsWindow(Model{Settings: m}),
		nsgotest.Idiom(core.IdiomDesktop), nsgotest.Size(480, 900))
	app.Press("id:settings-tab-clipboard")
	app.WaitFor("text:Editor", 2*time.Second)
	app.Press("id:settings-app-rules-0")
	waitRuleCheckbox(t, app, "settings-app-rule-0-copyPlain", false, false)
	app.Press("id:settings-app-rule-0-copyPlain")
	app.WaitUntil(2*time.Second, func() bool { return len(m.started) > 0 })
	if mode := <-m.started; mode != sourceapp.ModeCopyPlain {
		t.Fatalf("first save = %v", mode)
	}
	waitRuleCheckbox(t, app, "settings-app-rule-0-copyPlain", true, false)
	app.Press("id:settings-app-rule-0-pastePlain")
	waitRuleCheckbox(t, app, "settings-app-rule-0-pastePlain", true, false)
	select {
	case mode := <-m.started:
		t.Fatalf("second save %v started while the first was still pending", mode)
	case <-time.After(50 * time.Millisecond):
	}
	m.result <- nil
	app.WaitUntil(2*time.Second, func() bool { return len(m.started) > 0 })
	if mode := <-m.started; mode != sourceapp.ModeCopyPlain|sourceapp.ModePastePlain {
		t.Fatalf("second save lost a rule: %v", mode)
	}
	m.result <- errors.New("save failed")
	waitSettingsToast(t, app, settingsApplyNoticeID, i18n.T(i18n.NoticeSettingsFailed))
	waitRuleCheckbox(t, app, "settings-app-rule-0-copyPlain", true, false)
	waitRuleCheckbox(t, app, "settings-app-rule-0-pastePlain", false, false)
}
