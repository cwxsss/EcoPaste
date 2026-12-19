package webdav

import (
	"context"
	"log/slog"
	"sync/atomic"
	"time"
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
	return cfg.Enabled && cfg.AutoSyncOnChange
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
			if _, err := s.deps.SyncNow(ctx); err != nil {
				slog.Warn("webdav auto sync failed", "module", "webdav.scheduler", "error", err)
			}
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
			if _, err := s.deps.SyncNow(ctx); err != nil {
				slog.Warn("webdav periodic sync failed", "module", "webdav.scheduler", "error", err)
			}
			lastPeriodic = time.Now()
		}
	}
}
