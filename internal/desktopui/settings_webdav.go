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
	s.runWebDAVAction(i18n.T(i18n.SettingsWebDAVTestFailed), false, func(svc webdavSettingsModel) (string, error) {
		_, err := svc.TestWebDAV()
		return i18n.T(i18n.SettingsWebDAVTestOK), err
	})
}

func (s *settingsState) runWebDAVSync() {
	s.runWebDAVAction(i18n.T(i18n.SettingsWebDAVSyncFailed), true, func(svc webdavSettingsModel) (string, error) {
		result, err := svc.SyncWebDAV()
		return i18n.Tf(i18n.SettingsWebDAVSyncOK, result.UploadedItems, result.UploadedImages), err
	})
}

func (s *settingsState) runWebDAVRestore() {
	s.runWebDAVAction(i18n.T(i18n.SettingsWebDAVRestoreFail), true, func(svc webdavSettingsModel) (string, error) {
		result, err := svc.RestoreWebDAV()
		return i18n.Tf(i18n.SettingsWebDAVRestoreOK, result.RestoredItems, result.RestoredImages), err
	})
}

func (s *settingsState) runWebDAVAction(failure string, reload bool, run func(webdavSettingsModel) (string, error)) {
	svc := s.webdavService()
	if s.readOnly || svc == nil || s.post == nil || s.webdavBusy.Get() {
		return
	}
	s.commitWebDAVDraft()
	s.webdavBusy.Set(true)
	start := func() {
		go func() {
			success, err := run(svc)
			s.post(func() {
				s.webdavBusy.Set(false)
				if reload {
					s.refresh()
				}
				if err != nil {
					s.notices.notify(settingsWebDAVNoticeID, noticeFailure, failure, err.Error())
					return
				}
				s.notices.notify(settingsWebDAVNoticeID, noticeSuccess, success, "")
			})
		}()
	}
	if len(s.webdavWrites) > 0 {
		s.webdavAction = start
		return
	}
	start()
}

func (s *settingsState) webdavTextRow(title, path, placeholder string, masked bool, value func() string, disabled func() bool) ui.FormRow {
	return ui.FormRow{
		Title:    title,
		Disabled: disabled,
		Control: ui.Input{
			Value: func() string {
				if draft := s.webdavDraft.Get(); draft.path == path {
					return draft.value
				}
				return value()
			},
			Placeholder: placeholder,
			Masked:      masked,
			Disabled:    disabled,
			OnChange: func(v string) {
				if draft := s.webdavDraft.Get(); draft.path != path {
					s.commitWebDAVDraft()
				}
				s.webdavDraft.Set(webdavTextDraft{path, v})
			},
			OnSubmit: func(string) { s.commitWebDAVDraft() },
			OnBlur:   s.commitWebDAVDraft,
			Style:    core.Style{Width: core.Pt(220)},
			TestID:   "settings-" + path,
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
		boolRow(i18n.T(i18n.SettingsWebDAVEnabled), "", "webdav.enabled", func() bool { return state.values.Get().WebDAV.Enabled }, busy, apply),
		state.webdavTextRow(i18n.T(i18n.SettingsWebDAVEndpoint), "webdav.endpoint", "https://dav.example.com/", false, func() string { return state.values.Get().WebDAV.Endpoint }, busy),
		state.webdavTextRow(i18n.T(i18n.SettingsWebDAVUsername), "webdav.username", "", false, func() string { return state.values.Get().WebDAV.Username }, busy),
		state.webdavTextRow(i18n.T(i18n.SettingsWebDAVPassword), "webdav.password", "", true, func() string { return state.values.Get().WebDAV.Password }, busy),
		state.webdavTextRow(i18n.T(i18n.SettingsWebDAVRemoteDir), "webdav.remoteDir", "/EcoPaste/", false, func() string { return state.values.Get().WebDAV.RemoteDir }, busy),
		selectRow(i18n.T(i18n.SettingsWebDAVInterval), "", "webdav.syncIntervalMins",
			func() string { return strconv.FormatUint(uint64(state.values.Get().WebDAV.SyncIntervalMins), 10) },
			intervalOptions, busy, apply),
		boolRow(i18n.T(i18n.SettingsWebDAVAutoSync), "", "webdav.autoSyncOnChange", func() bool { return state.values.Get().WebDAV.AutoSyncOnChange }, busy, apply),
		boolRow(i18n.T(i18n.SettingsWebDAVIncremental), "", "webdav.incremental", func() bool { return state.values.Get().WebDAV.Incremental }, busy, apply),
		boolRow(i18n.T(i18n.SettingsWebDAVBackupData), "", "webdav.backupClipboard", func() bool { return state.values.Get().WebDAV.BackupClipboard }, busy, apply),
		boolRow(i18n.T(i18n.SettingsWebDAVBackupConfig), "", "webdav.backupSettings", func() bool { return state.values.Get().WebDAV.BackupSettings }, busy, apply),
		boolRow(i18n.T(i18n.SettingsWebDAVSyncText), "", "webdav.syncText", func() bool { return state.values.Get().WebDAV.SyncText }, busy, apply),
		boolRow(i18n.T(i18n.SettingsWebDAVSyncHTML), "", "webdav.syncHtml", func() bool { return state.values.Get().WebDAV.SyncHTML }, busy, apply),
		boolRow(i18n.T(i18n.SettingsWebDAVSyncRTF), "", "webdav.syncRtf", func() bool { return state.values.Get().WebDAV.SyncRTF }, busy, apply),
		boolRow(i18n.T(i18n.SettingsWebDAVSyncImage), "", "webdav.syncImage", func() bool { return state.values.Get().WebDAV.SyncImage }, busy, apply),
		boolRow(i18n.T(i18n.SettingsWebDAVSyncFiles), "", "webdav.syncFiles", func() bool { return state.values.Get().WebDAV.SyncFiles }, busy, apply),
		ui.FormRow{
			Title:      i18n.T(i18n.SettingsWebDAVStatus),
			Control:    actions,
			DetailFunc: lastStatus,
		},
	)
}
