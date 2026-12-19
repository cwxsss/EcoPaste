package desktopui

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/ayangweb/EcoPaste/internal/i18n"
	"github.com/ayangweb/EcoPaste/internal/presentation"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestWebDAVControlsReflectEdits(t *testing.T) {
	var v presentation.SettingsValues
	for _, name := range []string{"enabled", "autoSyncOnChange", "incremental", "backupClipboard", "backupSettings", "syncText", "syncHtml", "syncRtf", "syncImage", "syncFiles"} {
		v = applySettingValue(v, "webdav."+name, true)
	}
	v = applySettingValue(v, "webdav.syncIntervalMins", "15")
	w := v.WebDAV
	if !w.Enabled || !w.AutoSyncOnChange || !w.Incremental || !w.BackupClipboard || !w.BackupSettings || !w.SyncText || !w.SyncHTML || !w.SyncRTF || !w.SyncImage || !w.SyncFiles || w.SyncIntervalMins != 15 {
		t.Fatal("WebDAV toggles or interval still show their previous values")
	}
}

type davFormModel struct {
	*fakeSettings
	mu      sync.Mutex
	saved   map[string]any
	checked chan bool
	release chan struct{}
}

func (m *davFormModel) Apply(path string, value any) error {
	if path == "webdav.endpoint" {
		<-m.release
	}
	if m.applyErr != nil {
		return m.applyErr
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.saved[path] = value
	return nil
}

func (m *davFormModel) TestWebDAV() (presentation.WebDAVTestResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.checked <- m.saved["webdav.endpoint"] == "https://dav.example.test/" && m.saved["webdav.username"] == "alice" && m.saved["webdav.password"] == "fixture" && m.saved["webdav.remoteDir"] == "/work/"
	return presentation.WebDAVTestResult{}, nil
}
func (*davFormModel) SyncWebDAV() (presentation.WebDAVSyncResult, error) {
	return presentation.WebDAVSyncResult{}, nil
}
func (*davFormModel) RestoreWebDAV() (presentation.WebDAVRestoreResult, error) {
	return presentation.WebDAVRestoreResult{}, nil
}

func TestWebDAVTestWaitsForCompleteForm(t *testing.T) {
	for _, fail := range []bool{false, true} {
		name := "save"
		if fail {
			name = "failed save"
		}
		t.Run(name, func(t *testing.T) {
			m := &davFormModel{fakeSettings: &fakeSettings{}, saved: map[string]any{}, checked: make(chan bool, 1), release: make(chan struct{})}
			if fail {
				m.applyErr = errors.New("disk unavailable")
			}
			release := sync.OnceFunc(func() { close(m.release) })
			defer release()
			app := nsgotest.Start(t, SettingsWindow(Model{Settings: m}), nsgotest.Environment(panelTestEnv(core.LifecycleActive)), nsgotest.Size(540, 2050))
			app.Press("id:settings-tab-data")
			app.Type("id:settings-webdav.endpoint", "https://dav.")
			app.Type("id:settings-webdav.endpoint", "example.test/")
			app.Type("id:settings-webdav.username", "alice")
			app.Type("id:settings-webdav.password", "fixture")
			app.Type("id:settings-webdav.remoteDir", "/work/")
			app.Press("id:settings-webdav-test")
			release()
			if fail {
				waitSettingsToast(t, app, settingsApplyNoticeID, i18n.T(i18n.NoticeSettingsFailed))
				if len(m.checked) > 0 {
					t.Fatal("connection attempted after save failed")
				}
				return
			}
			app.WaitUntil(2*time.Second, func() bool { return len(m.checked) > 0 })
			select {
			case ok := <-m.checked:
				if !ok {
					t.Fatal("test ran with stale or incomplete connection settings")
				}
			default:
				t.Fatal("connection test did not start")
			}
		})
	}
}
