package desktopapp

import (
	"context"
	"time"

	"github.com/ayangweb/EcoPaste/internal/i18n"
	"github.com/ayangweb/EcoPaste/internal/presentation"
)

const webdavOperationTimeout = 2 * time.Minute

type webdavService interface {
	TestConnection(ctx context.Context) (presentation.WebDAVTestResult, error)
	SyncNow(ctx context.Context) (presentation.WebDAVSyncResult, error)
	Restore(ctx context.Context) (presentation.WebDAVRestoreResult, error)
}

func (s *desktopSettings) TestWebDAV() (presentation.WebDAVTestResult, error) {
	if s.webdav == nil {
		return presentation.WebDAVTestResult{}, i18n.Error(i18n.SettingsWebDAVTestFailed)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return s.webdav.TestConnection(ctx)
}

func (s *desktopSettings) SyncWebDAV() (presentation.WebDAVSyncResult, error) {
	if s.webdav == nil {
		return presentation.WebDAVSyncResult{}, i18n.Error(i18n.SettingsWebDAVSyncFailed)
	}
	ctx, cancel := context.WithTimeout(context.Background(), webdavOperationTimeout)
	defer cancel()
	return s.webdav.SyncNow(ctx)
}

func (s *desktopSettings) RestoreWebDAV() (presentation.WebDAVRestoreResult, error) {
	if s.webdav == nil {
		return presentation.WebDAVRestoreResult{}, i18n.Error(i18n.SettingsWebDAVRestoreFail)
	}
	ctx, cancel := context.WithTimeout(context.Background(), webdavOperationTimeout)
	defer cancel()
	return s.webdav.Restore(ctx)
}
