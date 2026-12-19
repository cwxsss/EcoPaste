package webdav

import (
	"context"
	"crypto/sha256"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ayangweb/EcoPaste/internal/settings"
)

const (
	schedulerTickInterval = 60 * time.Second
	schedulerDebounce     = 20 * time.Second
)

// Scheduler triggers debounced auto-syncs after local changes and periodic syncs.
type Scheduler struct {
	deps    *SyncDeps
	notify  chan struct{}
	pending atomic.Bool
	auth    authenticationBackoff
}

// NewScheduler creates a background scheduler bound to deps.
func NewScheduler(deps *SyncDeps) *Scheduler {
	return &Scheduler{
		deps:   deps,
		notify: make(chan struct{}, 1),
	}
}

// NotifyChange marks local data as changed so auto-sync fires after debounce.
func (s *Scheduler) NotifyChange() {
	if s == nil || !s.autoEnabled() {
		return
	}
	s.pending.Store(true)
	select {
	case s.notify <- struct{}{}:
	default:
	}
}

// Start runs the debounce and periodic sync loops until ctx is cancelled.
func (s *Scheduler) Start(ctx context.Context) {
	go s.runDebounce(ctx)
	go s.runPeriodic(ctx)
}

func (s *Scheduler) autoEnabled() bool {
	if s.deps == nil || s.deps.Store == nil {
		return false
	}
	cfg := s.deps.Store.Snapshot().WebDAV
	return cfg.Enabled && cfg.AutoSyncOnChange && strings.TrimSpace(cfg.Endpoint) != ""
}

// A server can deny access temporarily or restrict only one directory.
// Avoid polling the same denied connection every few seconds.
type authenticationBackoff struct {
	mu      sync.Mutex
	denied  [sha256.Size]byte
	retryAt time.Time
}

func webdavConfigFingerprint(cfg settings.WebDAV) [sha256.Size]byte {
	return sha256.Sum256([]byte(cfg.Endpoint + "\x00" + cfg.Username + "\x00" + cfg.Password + "\x00" + cfg.RemoteDir))
}

func (b *authenticationBackoff) allowed(cfg settings.WebDAV) bool {
	if !cfg.Enabled || strings.TrimSpace(cfg.Endpoint) == "" || (strings.TrimSpace(cfg.Username) == "") != (cfg.Password == "") {
		return false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return !time.Now().Before(b.retryAt) || b.denied != webdavConfigFingerprint(cfg)
}

func (b *authenticationBackoff) pause(cfg settings.WebDAV) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.denied = webdavConfigFingerprint(cfg)
	b.retryAt = time.Now().Add(5 * time.Minute)
}

func (s *Scheduler) syncAutomatically(ctx context.Context, cfg settings.WebDAV) {
	if !s.auth.allowed(cfg) {
		return
	}
	if _, err := s.deps.SyncNow(ctx); err != nil {
		if errors.Is(err, ErrAuthentication) {
			s.auth.pause(cfg)
		}
		slog.Warn("webdav automatic sync failed", "module", "webdav.scheduler", "error", err)
	}
}

func (s *Scheduler) runDebounce(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-s.notify:
		}
		for {
			timer := time.NewTimer(schedulerDebounce)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
			if s.pending.Swap(false) {
				continue
			}
			break
		}
		if s.autoEnabled() {
			s.syncAutomatically(ctx, s.deps.Store.Snapshot().WebDAV)
		}
	}
}

func (s *Scheduler) runPeriodic(ctx context.Context) {
	ticker := time.NewTicker(schedulerTickInterval)
	defer ticker.Stop()
	lastPeriodic := time.Now()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		if s.deps == nil || s.deps.Store == nil {
			continue
		}
		cfg := s.deps.Store.Snapshot().WebDAV
		if !cfg.Enabled || cfg.SyncIntervalMins == 0 {
			continue
		}
		interval := time.Duration(cfg.SyncIntervalMins) * time.Minute
		due := true
		if cfg.LastSyncAt != "" {
			if parsed, err := time.Parse(time.RFC3339, cfg.LastSyncAt); err == nil {
				due = time.Since(parsed) >= interval
			} else {
				due = time.Since(lastPeriodic) >= interval
			}
		}
		if due {
			s.syncAutomatically(ctx, cfg)
			lastPeriodic = time.Now()
		}
	}
}
