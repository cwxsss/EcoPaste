package webdav

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ayangweb/EcoPaste/internal/database"
	"github.com/ayangweb/EcoPaste/internal/settings"
)

const (
	livePushDebounce  = 500 * time.Millisecond
	livePullInterval  = 2500 * time.Millisecond
	liveDeviceDesktop = "desktop"
	liveDeviceHarmony = "harmony"
)

var livePushRetryDelays = []time.Duration{500 * time.Millisecond, 2 * time.Second}

// LiveSync bridges desktop copy events and HarmonyOS live_text.json updates.
type LiveSync struct {
	Store       *settings.Store
	DB          func() *database.DB
	ApplyRemote func(ctx context.Context, text string) error

	lastSeenRemote atomic.Int64
	lastLocalCopy  atomic.Int64

	pushMu      sync.Mutex
	pushPending *CopyEvent
	pushCh      chan struct{}
	auth        authenticationBackoff
}

// NewLiveSync constructs a live clipboard bridge.
func NewLiveSync(store *settings.Store, db func() *database.DB, applyRemote func(context.Context, string) error) *LiveSync {
	return &LiveSync{
		Store:       store,
		DB:          db,
		ApplyRemote: applyRemote,
		pushCh:      make(chan struct{}, 1),
	}
}

// NotifyCopy records a genuine OS copy event. Manual refreshes, restores, and
// remote HarmonyOS writes must not call this method.
func (l *LiveSync) NotifyCopy(event CopyEvent) {
	if l == nil || event.ItemID == "" || event.EventID == "" || !l.enabled() {
		return
	}
	for {
		current := l.lastLocalCopy.Load()
		if event.Timestamp < current {
			return
		}
		if l.lastLocalCopy.CompareAndSwap(current, event.Timestamp) {
			break
		}
	}
	l.pushMu.Lock()
	copyEvent := event
	l.pushPending = &copyEvent
	l.pushMu.Unlock()
	select {
	case l.pushCh <- struct{}{}:
	default:
	}
}

// Start launches background push and pull workers until ctx is cancelled.
func (l *LiveSync) Start(ctx context.Context) {
	go l.runPushLoop(ctx)
	go l.runPullLoop(ctx)
}

func (l *LiveSync) enabled() bool {
	if l.Store == nil {
		return false
	}
	cfg := l.Store.Snapshot().WebDAV
	return cfg.Enabled && strings.TrimSpace(cfg.Endpoint) != "" && cfg.SyncText
}

func (l *LiveSync) runPushLoop(ctx context.Context) {
	pushedEvent := ""
	for {
		select {
		case <-ctx.Done():
			return
		case <-l.pushCh:
		}
		timer := time.NewTimer(livePushDebounce)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		l.pushMu.Lock()
		event := l.pushPending
		l.pushPending = nil
		l.pushMu.Unlock()
		if event == nil || !l.enabled() || pushedEvent == event.EventID {
			continue
		}
		if err := l.pushOne(ctx, *event); err == nil {
			pushedEvent = event.EventID
		} else {
			slog.Debug("webdav live text push failed", "module", "webdav.live", "error", err)
		}
	}
}

func (l *LiveSync) pushOne(ctx context.Context, event CopyEvent) error {
	db := l.DB()
	if db == nil {
		return nil
	}
	item, err := db.FindByID(ctx, event.ItemID)
	if err != nil || item == nil || item.Kind != database.KindText {
		return err
	}
	plain := item.Content
	if item.SubKind != nil && (*item.SubKind == database.SubHTML || *item.SubKind == database.SubRTF) {
		if item.SearchText != nil && strings.TrimSpace(*item.SearchText) != "" {
			plain = *item.SearchText
		}
	}
	if strings.TrimSpace(plain) == "" {
		return nil
	}

	cfg := l.Store.Snapshot().WebDAV
	if !cfg.SyncText || !l.auth.allowed(cfg) {
		return nil
	}
	client, err := NewClient(cfg.Endpoint, cfg.Username, cfg.Password)
	if err != nil {
		return err
	}
	remotePath := NormalizeDir(cfg.RemoteDir) + "/" + LiveTextFileName
	payload := LivePayload{
		Text:      plain,
		Device:    liveDeviceDesktop,
		Timestamp: event.Timestamp,
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	var lastErr error
	attempts := make([]time.Duration, 0, 1+len(livePushRetryDelays))
	attempts = append(attempts, 0)
	attempts = append(attempts, livePushRetryDelays...)
	for _, delay := range attempts {
		if delay > 0 {
			timer := time.NewTimer(delay)
			select {
			case <-ctx.Done():
				timer.Stop()
				return ctx.Err()
			case <-timer.C:
			}
		}
		if !l.enabled() || l.lastLocalCopy.Load() > payload.Timestamp {
			return nil
		}
		newer, err := remotePayloadIsNewer(ctx, client, remotePath, payload.Timestamp)
		if err != nil {
			if errors.Is(err, ErrAuthentication) {
				l.auth.pause(cfg)
				return err
			}
			lastErr = err
			continue
		}
		if newer || !l.enabled() || l.lastLocalCopy.Load() > payload.Timestamp {
			return nil
		}
		if err := client.Put(ctx, remotePath, data, "application/json"); err != nil {
			if errors.Is(err, ErrAuthentication) {
				l.auth.pause(cfg)
				return err
			}
			lastErr = err
			continue
		}
		return nil
	}
	return lastErr
}

func remotePayloadIsNewer(ctx context.Context, client *Client, remotePath string, localTS int64) (bool, error) {
	data, err := client.Get(ctx, remotePath)
	if err != nil || len(data) == 0 {
		return false, err
	}
	var remote LivePayload
	if err := json.Unmarshal(data, &remote); err != nil {
		return false, nil
	}
	return remote.Timestamp > localTS, nil
}

func (l *LiveSync) runPullLoop(ctx context.Context) {
	ticker := time.NewTicker(livePullInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		if !l.enabled() {
			continue
		}
		if err := l.PullOnce(ctx); err != nil {
			slog.Debug("webdav live text pull check", "module", "webdav.live", "error", err)
		}
	}
}

// PullOnce checks live_text.json once and applies newer HarmonyOS text locally.
func (l *LiveSync) PullOnce(ctx context.Context) error {
	if !l.enabled() {
		return nil
	}
	cfg := l.Store.Snapshot().WebDAV
	if !cfg.SyncText || !l.auth.allowed(cfg) {
		return nil
	}
	client, err := NewClient(cfg.Endpoint, cfg.Username, cfg.Password)
	if err != nil {
		return err
	}
	remotePath := NormalizeDir(cfg.RemoteDir) + "/" + LiveTextFileName
	data, err := client.Get(ctx, remotePath)
	if err != nil || len(data) == 0 {
		if errors.Is(err, ErrAuthentication) {
			l.auth.pause(cfg)
		}
		return err
	}
	var payload LivePayload
	if err := json.Unmarshal(data, &payload); err != nil {
		return err
	}
	if !l.enabled() || payload.Device != liveDeviceHarmony || strings.TrimSpace(payload.Text) == "" {
		return nil
	}
	if payload.Timestamp <= l.lastSeenRemote.Load() || payload.Timestamp <= l.lastLocalCopy.Load() {
		return nil
	}
	if l.ApplyRemote != nil {
		if err := l.ApplyRemote(ctx, payload.Text); err != nil {
			return err
		}
	}
	l.lastSeenRemote.Store(payload.Timestamp)
	return nil
}
