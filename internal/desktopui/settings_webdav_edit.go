package desktopui

import (
	"github.com/ayangweb/EcoPaste/internal/i18n"
	"github.com/ayangweb/EcoPaste/internal/presentation"
)

type webdavTextDraft struct{ path, value string }

type webdavEdit struct {
	path  string
	value any
}

// Keep partial addresses and passwords out of the background sync workers.
func (s *settingsState) commitWebDAVDraft() {
	draft := s.webdavDraft.Get()
	if draft.path == "" {
		return
	}
	s.webdavDraft.Set(webdavTextDraft{})
	s.apply(draft.path, draft.value)
}

// Only the UI thread owns the queue. A test, sync or restore must see every
// preceding write, even when a previous save is still waiting on disk.
func (s *settingsState) saveNextWebDAV() {
	edit := s.webdavWrites[0]
	go func() {
		err := s.model.Apply(edit.path, edit.value)
		s.post(func() {
			if err != nil {
				s.webdavWrites = nil
				s.webdavAction = nil
				s.webdavBusy.Set(false)
				s.notices.notify(settingsApplyNoticeID, noticeFailure, i18n.T(i18n.NoticeSettingsFailed), err.Error())
				s.refresh()
				return
			}
			s.webdavWrites = s.webdavWrites[1:]
			if len(s.webdavWrites) > 0 {
				s.saveNextWebDAV()
				return
			}
			s.webdavWrites = nil
			s.notices.dismiss(settingsApplyNoticeID)
			if action := s.webdavAction; action != nil {
				s.webdavAction = nil
				action()
			}
		})
	}()
}

func applyWebDAVSetting(w *presentation.WebDAVSettings, path string, value any) {
	text, _ := value.(string)
	switch path {
	case "webdav.endpoint":
		w.Endpoint = text
	case "webdav.username":
		w.Username = text
	case "webdav.password":
		w.Password = text
	case "webdav.remoteDir":
		w.RemoteDir = text
	case "webdav.syncIntervalMins":
		if n, ok := settingUint(value); ok {
			w.SyncIntervalMins = n
		}
	case "webdav.enabled":
		w.Enabled = value == true
	case "webdav.autoSyncOnChange":
		w.AutoSyncOnChange = value == true
	case "webdav.incremental":
		w.Incremental = value == true
	case "webdav.backupClipboard":
		w.BackupClipboard = value == true
	case "webdav.backupSettings":
		w.BackupSettings = value == true
	case "webdav.syncText":
		w.SyncText = value == true
	case "webdav.syncHtml":
		w.SyncHTML = value == true
	case "webdav.syncRtf":
		w.SyncRTF = value == true
	case "webdav.syncImage":
		w.SyncImage = value == true
	case "webdav.syncFiles":
		w.SyncFiles = value == true
	}
}
