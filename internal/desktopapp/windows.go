//go:build windows

package desktopapp

import (
	"context"
	"log/slog"
	"path/filepath"
	"sync"
	"time"

	"github.com/ayangweb/EcoPaste/internal/autostart"
	"github.com/ayangweb/EcoPaste/internal/database"
	"github.com/ayangweb/EcoPaste/internal/desktopui"
	"github.com/ayangweb/EcoPaste/internal/i18n"
	"github.com/ayangweb/EcoPaste/internal/logging"
	"github.com/ayangweb/EcoPaste/internal/native/windows"
	"github.com/ayangweb/EcoPaste/internal/presentation"
	"github.com/ayangweb/EcoPaste/internal/settings"
	"github.com/ayangweb/EcoPaste/internal/sound"
	"github.com/ayangweb/EcoPaste/internal/sourceapp"
	"github.com/ayangweb/EcoPaste/internal/storage"
	"github.com/ayangweb/EcoPaste/internal/webdav"
	"github.com/google/uuid"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
)

type windowsHistory struct {
	db             *database.DB
	store          *settings.Store
	images         *storage.ImageStore
	appIcons       *storage.AppIconStore
	fileIcons      *windowsFileIconCache
	runtime        *windowsClipboardRuntime
	changed        <-chan struct{}
	policy         *sourceapp.Policy
	excluded       func(string) bool
	pasteMu        sync.Mutex
	pasteTarget    string
	drag           dragState
	imageSizesOnce sync.Once
	imageSizes     *fileImageSizeCache
	onPaste        func(context.Context) error
	onHide         func()
	openURL        func(string) error
	openPath       func(string) error
	revealPath     func(string) error
	saveFile       func(context.Context, core.SaveOptions) (bool, error)
}

func newPlatformRunner() (*runner, error) {
	paths, err := storage.Default()
	if err != nil {
		return nil, err
	}
	pathBox := newWindowsPathBox(paths)
	store, err := settings.Open(filepath.Join(paths.Config, settings.FileName))
	if err != nil {
		return nil, err
	}
	db, err := database.Open(filepath.Join(paths.DB, "clipboard.db"))
	if err != nil {
		return nil, err
	}
	windowState, err := storage.OpenWindowState(paths.State)
	if err != nil {
		db.Close()
		return nil, err
	}
	policy := sourceapp.NewPolicy()
	initCtx := context.Background()
	if err := db.SeedSourceAppPermissions(initCtx, sourceapp.Defaults()); err != nil {
		db.Close()
		return nil, err
	}
	permissions, err := db.ListSourceAppPermissions(initCtx)
	if err != nil {
		db.Close()
		return nil, err
	}
	policy.Replace(permissions)
	images := storage.NewImageStore(paths.Resources)
	appIcons := storage.NewAppIconStore(paths.Resources)
	iconCache := newWindowsAppIconCache(appIcons)
	fileIcons := storage.NewFileIconStore(paths.Resources)
	fileIconCache := newWindowsFileIconCache(db, fileIcons)
	sourceApps := newWindowsSourceApps(db, policy, appIcons, iconCache)
	runtime := newWindowsClipboardRuntime(
		db, images, store, policy,
		windowsClipboardSource{icons: iconCache}, windowsClipboardWriter{}, 0, historyCleanupInterval,
		fileIconCache, appIcons, fileIcons,
	)
	webdavCtx, stopWebDAV := context.WithCancel(context.Background())
	webdavDeps := &webdav.SyncDeps{
		Store: store,
		DB:    func() *database.DB { return db },
		Images: func() *storage.ImageStore {
			return images
		},
		ConfigDir: func() string {
			if current := pathBox.Load(); current != nil {
				return current.Config
			}
			return paths.Config
		},
		AppVersion: core.App().Version,
		OnRestored: runtime.signal,
	}
	webdavScheduler := webdav.NewScheduler(webdavDeps)
	webdavLive := webdav.NewLiveSync(store, func() *database.DB { return db }, runtime.applyRemoteText)
	runtime.onCaptured = func(itemID string, kind database.Kind, timestamp int64) {
		webdavScheduler.NotifyChange()
		if kind == database.KindText {
			webdavLive.NotifyCopy(webdav.CopyEvent{
				ItemID:    itemID,
				EventID:   uuid.NewString(),
				Timestamp: timestamp,
			})
		}
	}
	webdavScheduler.Start(webdavCtx)
	webdavLive.Start(webdavCtx)
	history := &windowsHistory{
		db: db, store: store, images: images, appIcons: appIcons, fileIcons: fileIconCache, runtime: runtime,
		changed: runtime.changed, policy: policy, excluded: sourceApps.Excluded,
	}
	logger, logErr := logging.Open(paths.Logs)
	if logErr != nil {
		slog.Error("open log files", "module", "desktopapp.startup", "error", logErr)
	}
	slog.Info("application storage ready", "module", "desktopapp.startup")
	config := &desktopSettings{
		store:  store,
		webdav: webdavDeps,
		dataDir: func() string {
			if current := pathBox.Load(); current != nil {
				return current.Root
			}
			return ""
		},
		canRestoreDataDir: func() bool {
			current := pathBox.Load()
			return current != nil && filepath.Clean(current.Root) != filepath.Clean(current.Bootstrap)
		},
		listApps: func() []presentation.SettingsApp {
			apps, err := sourceApps.List(context.Background())
			if err != nil {
				slog.Error("list source apps", "module", "desktopapp.settings", "error", err)
				return nil
			}
			return apps
		},
		setAppMode: sourceApps.SetMode,
		copyDiagnostics: func() error {
			report := windowsDiagnostics(pathBox.Load(), store, db, time.Now())
			if report == "" {
				return i18n.Error(i18n.SettingsCopyFailed)
			}
			return history.copyText(report)
		},
	}
	snapshot := store.Snapshot()
	current := &runner{
		model: desktopui.Model{
			History:  history,
			Settings: config,
			Version:  core.App().Version,
			AppIcon:  appIconPNG,
		},
		theme:           string(snapshot.Appearance.Theme),
		language:        string(snapshot.Appearance.Language),
		startHidden:     true,
		startup:         snapshot.General,
		beforeShowPanel: history.rememberPasteTarget,
		placer: newPanelPlacer(windowState, func() string {
			return string(store.Snapshot().Clipboard.Window.Position)
		}),
		closeFunc: func() error {
			stopWebDAV()
			windows.SetWinVHook(false, nil)
			runtime.stop()
			err := db.Close()
			if logger != nil {
				if closeErr := logger.Close(); err == nil {
					err = closeErr
				}
			}
			return err
		},
	}
	focusHost := newWindowsPanelFocusHost()
	current.model.ModifierHeld = focusHost.controlHeld
	current.panelNoActivate = false
	current.beforePanelReveal = focusHost.beforeReveal
	current.onPanelShown = focusHost.shown
	current.onPanelReshown = focusHost.reshown
	current.beforePanelHide = focusHost.beforeHide
	current.afterPanelHide = focusHost.afterHide
	current.onApp = func(app *core.Scope, navigate func(string), togglePanel func()) {
		sounds := newWindowsSounds(app, store, pathBox.Load().Resources)
		config.sounds = sounds
		runtime.setSounds(sounds)
		loginItem := autostart.New(app)
		loginItem.SyncAsync(store)
		config.onAutoStart = loginItem.ApplySetting
		config.openDataDir = func() error { return openFolder(app, pathBox.Load().Root) }
		config.checkUpdates = func() (desktopui.UpdateCheck, error) {
			return checkWindowsUpdates(app)
		}
		config.openLogs = func() error {
			return openFolderWithFailure(app, pathBox.Load().Logs, i18n.OpenLogsFailed)
		}
		config.openLink = func(target string) error { return openExternalURL(app, target) }
		resizer := newSettingsWindowResizer()
		config.resizeSettings = resizer.resize
		history.openURL = func(target string) error { return openExternalURL(app, target) }
		history.openPath = func(path string) error {
			return openFileWithFailure(app, path, i18n.ErrorOpenFile)
		}
		history.revealPath = func(path string) error {
			return revealFileWithFailure(app, path, i18n.NoticeRevealFailed)
		}
		history.saveFile = func(ctx context.Context, options core.SaveOptions) (bool, error) {
			return saveFileWithContext(ctx, app, options)
		}
		var desktopShell *shell
		config.onAppearance = func(theme, language string) {
			app.Post(func() {
				applyTheme(app, theme)
				resolved := i18n.ResolveLanguage(language, "")
				i18n.Publish(resolved)
				if desktopShell != nil {
					desktopShell.applyApplicationMenu(string(resolved))
					desktopShell.applyDockMenu(string(resolved))
				}
			})
		}
		desktopShell = newShell(app, snapshot, navigate, togglePanel)
		desktopShell.paused = runtime.watcher.Paused
		desktopShell.onTogglePause = func() { runtime.watcher.SetPaused(!runtime.watcher.Paused()) }
		desktopShell.onCheckUpdates = func() {
			checkWindowsUpdatesFromShell(app, func() {
				navigate(desktopui.PageSettings)
				if current.requestUpdate != nil {
					current.requestUpdate()
				}
			})
		}
		desktopShell.onRestart = func() { desktop.Restart(app) }
		desktopShell.wakeBlocked = func() bool {
			id, _ := windows.ForegroundApp()
			return policy.BlocksWake(id)
		}
		config.onTrayIcon = func(visible bool) {
			app.Post(func() { desktopShell.setTray(visible) })
		}
		config.onShortcuts = desktopShell.applyShortcuts
		config.onShortcutRecording = desktopShell.setShortcutsSuspended
		toggleWinV := func() {
			if desktopShell.wakeBlocked != nil && desktopShell.wakeBlocked() {
				return
			}
			togglePanel()
		}
		config.onWinV = func(enabled bool) {
			windows.SetWinVHook(enabled, toggleWinV)
		}
		desktopShell.onWinV = config.onWinV
		desktopShell.onWinVSuspend = windows.SuspendWinVHook
		if snapshot.Shortcuts.TakeOverWinV {
			windows.SetWinVHook(true, toggleWinV)
		}
		desktopShell.applyApplicationMenu(string(i18n.Current()))
		desktopShell.applyDockMenu(string(i18n.Current()))
		backup := &windowsBackup{
			app: app, paths: paths, pathBox: pathBox, store: store, db: db, runtime: runtime,
			policy: policy, images: images, appIcons: appIcons, iconCache: iconCache,
			fileIcons: fileIcons, fileIconCache: fileIconCache,
			sounds: sounds, windowState: windowState, logger: logger,
			syncAutostart: func(ctx context.Context) error {
				return loginItem.SyncStored(ctx, store)
			},
			applyRuntime: func(next settings.Settings) {
				config.onAppearance(string(next.Appearance.Theme), string(next.Appearance.Language))
				config.onTrayIcon(next.General.TrayIcon)
				if err := config.onShortcuts(next.Shortcuts, ""); err != nil {
					slog.Error("apply restored shortcuts", "module", "desktopapp.backup", "error", err)
				}
			},
		}
		config.backup = backup
		config.changeDataDir = backup.ChangeDataDir
		config.restoreDefaultDataDir = backup.RestoreDefaultDataDir
	}
	current.onPanel = func(app *core.Scope, panel *desktop.Window) {
		history.onHide = func() {
			app.Post(func() {
				if panel != nil && !current.model.Pinned.Get() && current.hidePanel != nil {
					current.hidePanel()
				}
			})
		}
		history.onPaste = func(ctx context.Context) error {
			return pasteIntoForeground(ctx, app, func() func(bool) {
				pinned := current.model.Pinned != nil && current.model.Pinned.Get()
				return preparePanelPaste(
					pinned,
					func() {
						if current.hidePanel != nil {
							current.hidePanel()
						}
						focusHost.restorePasteTarget()
					},
					current.showPanel,
					focusHost.restorePasteTarget,
					func() {
						focusHost.reshown(app, panel, nil)
					},
				)
			}, func() {
				runtime.triggerSound(sound.Paste)
			})
		}
	}
	return current, nil
}
