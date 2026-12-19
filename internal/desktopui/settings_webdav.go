package desktopui

import (
	"strconv"

	"github.com/ayangweb/EcoPaste/internal/i18n"
	"github.com/ayangweb/EcoPaste/internal/presentation"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui"
)

type webdavSettingsModel interface {
	TestWebDAV() (presentation.WebDAVTestResult, error)
	SyncWebDAV() (presentation.WebDAVSyncResult, error)
	RestoreWebDAV() (presentation.WebDAVRestoreResult, error)
}

func (s *settingsState) webdavService() webdavSettingsModel {
	if s.model == nil {
		return nil
	}
	svc, ok := s.model.(webdavSettingsModel)
	if !ok {
		return nil
	}
	return svc
}

func (s *settingsState) runWebDAVTest() {
	svc := s.webdavService()
	if svc == nil || s.post == nil || s.webdavBusy.Get() {
		return
	}
	s.webdavBusy.Set(true)
	go func() {
		_, err := svc.TestWebDAV()
		s.post(func() {
			s.webdavBusy.Set(false)
			if err != nil {
				s.notices.notify(settingsWebDAVNoticeID, noticeFailure, i18n.T(i18n.SettingsWebDAVTestFailed), err.Error())
				return
			}
			s.notices.notify(settingsWebDAVNoticeID, noticeSuccess, i18n.T(i18n.SettingsWebDAVTestOK), "")
		})
	}()
}

func (s *settingsState) runWebDAVSync() {
	svc := s.webdavService()
	if svc == nil || s.post == nil || s.webdavBusy.Get() {
		return
	}
	s.webdavBusy.Set(true)
	go func() {
		result, err := svc.SyncWebDAV()
		s.post(func() {
			s.webdavBusy.Set(false)
			if s.model != nil {
				s.values.Set(s.model.Load())
			}
			if err != nil {
				s.notices.notify(settingsWebDAVNoticeID, noticeFailure, i18n.T(i18n.SettingsWebDAVSyncFailed), err.Error())
				return
			}
			s.notices.notify(settingsWebDAVNoticeID, noticeSuccess, i18n.Tf(i18n.SettingsWebDAVSyncOK, result.UploadedItems, result.UploadedImages), "")
		})
	}()
}

func (s *settingsState) runWebDAVRestore() {
	svc := s.webdavService()
	if svc == nil || s.post == nil || s.webdavBusy.Get() {
		return
	}
	s.webdavBusy.Set(true)
	go func() {
		result, err := svc.RestoreWebDAV()
		s.post(func() {
			s.webdavBusy.Set(false)
			if s.model != nil {
				s.values.Set(s.model.Load())
			}
			if err != nil {
				s.notices.notify(settingsWebDAVNoticeID, noticeFailure, i18n.T(i18n.SettingsWebDAVRestoreFail), err.Error())
				return
			}
			s.notices.notify(settingsWebDAVNoticeID, noticeSuccess, i18n.Tf(i18n.SettingsWebDAVRestoreOK, result.RestoredItems, result.RestoredImages), "")
		})
	}()
}

func webdavTextRow(title, path, placeholder string, masked bool, value func() string, disabled func() bool, apply applyFunc) ui.FormRow {
	return ui.FormRow{
		Title:    title,
		Disabled: disabled,
		Control: ui.Input{
			Value:       value,
			Placeholder: placeholder,
			Masked:      masked,
			Disabled:    disabled,
			OnChange:    func(v string) { apply(path, v) },
			Style:       core.Style{Width: core.Pt(220)},
			TestID:      "settings-" + path,
		},
	}
}

func webdavSettingsSection(cx *core.Scope, state *settingsState, output ui.Colors, disabled func() bool, apply applyFunc) core.Node {
	busy := func() bool { return disabled() || state.webdavBusy.Get() }
	intervalOptions := []ui.Option[string]{
		{Value: "0", LabelFunc: func() string { return i18n.T(i18n.SettingsWebDAVIntervalOff) }},
		{Value: "5", LabelFunc: func() string { return i18n.Tf(i18n.SettingsWebDAVMinutes, 5) }},
		{Value: "15", LabelFunc: func() string { return i18n.Tf(i18n.SettingsWebDAVMinutes, 15) }},
		{Value: "30", LabelFunc: func() string { return i18n.Tf(i18n.SettingsWebDAVMinutes, 30) }},
		{Value: "60", LabelFunc: func() string { return i18n.Tf(i18n.SettingsWebDAVMinutes, 60) }},
	}
	actions := core.View{
		Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 8},
		Children: []core.Node{
			settingsActionButton(func() string { return i18n.T(i18n.SettingsWebDAVTest) }, "settings-webdav-test", false, busy, state.runWebDAVTest),
			settingsActionButton(func() string { return i18n.T(i18n.SettingsWebDAVSyncNow) }, "settings-webdav-sync", false, busy, state.runWebDAVSync),
			settingsActionButton(func() string { return i18n.T(i18n.SettingsWebDAVRestore) }, "settings-webdav-restore", false, busy, state.runWebDAVRestore),
		},
	}
	lastStatus := func() string {
		w := state.values.Get().WebDAV
		if w.LastSyncAt == "" {
			return i18n.T(i18n.SettingsWebDAVNever)
		}
		if w.LastSyncStatus == "failed" && w.LastSyncError != "" {
			return w.LastSyncAt + " · " + w.LastSyncError
		}
		return w.LastSyncAt
	}
	return settingsSection(cx, output, i18n.T(i18n.SettingsWebDAVGroup), &settingsHelp{
		key: i18n.SettingsWebDAVHint,
		id:  "settings-info-webdav",
	},
		boolRow(i18n.T(i18n.SettingsWebDAVEnabled), "", "webdav.enabled", func() bool { return state.values.Get().WebDAV.Enabled }, disabled, apply),
		webdavTextRow(i18n.T(i18n.SettingsWebDAVEndpoint), "webdav.endpoint", "https://dav.example.com/", false, func() string { return state.values.Get().WebDAV.Endpoint }, disabled, apply),
		webdavTextRow(i18n.T(i18n.SettingsWebDAVUsername), "webdav.username", "", false, func() string { return state.values.Get().WebDAV.Username }, disabled, apply),
		webdavTextRow(i18n.T(i18n.SettingsWebDAVPassword), "webdav.password", "", true, func() string { return state.values.Get().WebDAV.Password }, disabled, apply),
		webdavTextRow(i18n.T(i18n.SettingsWebDAVRemoteDir), "webdav.remoteDir", "/EcoPaste/", false, func() string { return state.values.Get().WebDAV.RemoteDir }, disabled, apply),
		selectRow(i18n.T(i18n.SettingsWebDAVInterval), "", "webdav.syncIntervalMins",
			func() string { return strconv.FormatUint(uint64(state.values.Get().WebDAV.SyncIntervalMins), 10) },
			intervalOptions, disabled, apply),
		boolRow(i18n.T(i18n.SettingsWebDAVAutoSync), "", "webdav.autoSyncOnChange", func() bool { return state.values.Get().WebDAV.AutoSyncOnChange }, disabled, apply),
		boolRow(i18n.T(i18n.SettingsWebDAVIncremental), "", "webdav.incremental", func() bool { return state.values.Get().WebDAV.Incremental }, disabled, apply),
		boolRow(i18n.T(i18n.SettingsWebDAVBackupData), "", "webdav.backupClipboard", func() bool { return state.values.Get().WebDAV.BackupClipboard }, disabled, apply),
		boolRow(i18n.T(i18n.SettingsWebDAVBackupConfig), "", "webdav.backupSettings", func() bool { return state.values.Get().WebDAV.BackupSettings }, disabled, apply),
		boolRow(i18n.T(i18n.SettingsWebDAVSyncText), "", "webdav.syncText", func() bool { return state.values.Get().WebDAV.SyncText }, disabled, apply),
		boolRow(i18n.T(i18n.SettingsWebDAVSyncHTML), "", "webdav.syncHtml", func() bool { return state.values.Get().WebDAV.SyncHTML }, disabled, apply),
		boolRow(i18n.T(i18n.SettingsWebDAVSyncRTF), "", "webdav.syncRtf", func() bool { return state.values.Get().WebDAV.SyncRTF }, disabled, apply),
		boolRow(i18n.T(i18n.SettingsWebDAVSyncImage), "", "webdav.syncImage", func() bool { return state.values.Get().WebDAV.SyncImage }, disabled, apply),
		boolRow(i18n.T(i18n.SettingsWebDAVSyncFiles), "", "webdav.syncFiles", func() bool { return state.values.Get().WebDAV.SyncFiles }, disabled, apply),
		ui.FormRow{
			Title:   i18n.T(i18n.SettingsWebDAVStatus),
			Control: actions,
			Detail:  lastStatus(),
		},
	)
}
