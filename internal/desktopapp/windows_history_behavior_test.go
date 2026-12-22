//go:build windows

package desktopapp

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/ayangweb/EcoPaste/internal/clipboard"
	"github.com/ayangweb/EcoPaste/internal/database"
	"github.com/ayangweb/EcoPaste/internal/presentation"
	"github.com/ayangweb/EcoPaste/internal/settings"
)

func newBehaviorHistory(t *testing.T) *windowsHistory {
	t.Helper()
	store, err := settings.Open(filepath.Join(t.TempDir(), settings.FileName))
	if err != nil {
		t.Fatal(err)
	}
	return &windowsHistory{store: store}
}

func TestWindowsPanelOptionsFollowAutoPasteMode(t *testing.T) {
	cases := []struct {
		mode     settings.AutoPaste
		behavior presentation.PanelBehavior
	}{
		{settings.AutoPasteDisabled, presentation.PanelBehavior{}},
		{settings.AutoPasteSingleClickPaste, presentation.PanelBehavior{SingleClick: true, Paste: true}},
		{settings.AutoPasteSingleClickCopy, presentation.PanelBehavior{SingleClick: true}},
		{settings.AutoPasteDoubleClickPaste, presentation.PanelBehavior{DoubleClick: true, Paste: true}},
		{settings.AutoPasteDoubleClickCopy, presentation.PanelBehavior{DoubleClick: true}},
	}
	for _, tc := range cases {
		history := newBehaviorHistory(t)
		if _, err := history.store.Update(map[string]any{
			"clipboard": map[string]any{"content": map[string]any{"autoPaste": string(tc.mode)}},
		}); err != nil {
			t.Fatal(err)
		}
		if got := history.PanelOptions().Behavior; got != tc.behavior {
			t.Errorf("mode %s behavior = %+v, want %+v", tc.mode, got, tc.behavior)
		}
	}
}

func TestWindowsPanelOptionsFollowDisplayDensity(t *testing.T) {
	cases := []struct {
		density settings.Density
		display presentation.PanelDisplay
	}{
		{settings.DensityCompact, presentation.PanelDisplay{TextMaxLines: 1, ImageMaxHeight: 40, FileMaxCount: 2, ShowOriginal: true}},
		{settings.DensityStandard, presentation.PanelDisplay{TextMaxLines: 3, ImageMaxHeight: 64, FileMaxCount: 3, ShowOriginal: true}},
		{settings.DensityComfortable, presentation.PanelDisplay{TextMaxLines: 5, ImageMaxHeight: 100, FileMaxCount: 4, ShowOriginal: true}},
	}
	for _, tc := range cases {
		history := newBehaviorHistory(t)
		if _, err := history.store.Update(map[string]any{
			"clipboard": map[string]any{"display": map[string]any{"density": string(tc.density)}},
		}); err != nil {
			t.Fatal(err)
		}
		if got := history.PanelOptions().Display; got != tc.display {
			t.Errorf("density %s display = %+v, want %+v", tc.density, got, tc.display)
		}
	}
}

func TestWindowsOpenBehaviorFollowsWindowSettings(t *testing.T) {
	history := newBehaviorHistory(t)
	if got := history.OpenBehavior(); got != (presentation.HistoryOpenBehavior{Filter: "preserve", GroupID: "preserve"}) {
		t.Fatalf("default open behavior = %+v", got)
	}

	if _, err := history.store.Update(map[string]any{
		"clipboard": map[string]any{"window": map[string]any{"scrollToTopOnOpen": true}},
	}); err != nil {
		t.Fatal(err)
	}
	if got := history.OpenBehavior(); got != (presentation.HistoryOpenBehavior{ScrollTop: true, Filter: "preserve", GroupID: "preserve"}) {
		t.Fatalf("scroll-top open behavior = %+v", got)
	}

	if _, err := history.store.Update(map[string]any{
		"clipboard": map[string]any{"window": map[string]any{"clearFiltersOnOpen": true}},
	}); err != nil {
		t.Fatal(err)
	}
	if got := history.OpenBehavior(); got != (presentation.HistoryOpenBehavior{ScrollTop: true}) {
		t.Fatalf("clear-filters open behavior = %+v", got)
	}
}

func TestWindowsCopyAndPasteMoveReusedItemFirst(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	db, err := database.Open(filepath.Join(dir, "clipboard.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	store, err := settings.Open(filepath.Join(dir, settings.FileName))
	if err != nil {
		t.Fatal(err)
	}
	changed := make(chan struct{}, 4)
	writer := &fakeClipboardWriter{source: &fakeClipboardSource{}}
	runtime := &windowsClipboardRuntime{
		service: &clipboard.Service{
			DB:     db,
			Writer: writer,
			Guard:  clipboard.NewGuard(),
		},
		store:   store,
		changed: changed,
	}
	history := &windowsHistory{
		db:      db,
		store:   store,
		runtime: runtime,
		changed: changed,
		onPaste: func(context.Context) error { return nil },
	}
	firstID, _, err := db.Upsert(ctx, &database.Item{Kind: database.KindText, Content: "first"})
	if err != nil {
		t.Fatal(err)
	}
	secondID, _, err := db.Upsert(ctx, &database.Item{Kind: database.KindText, Content: "second"})
	if err != nil {
		t.Fatal(err)
	}
	thirdID, _, err := db.Upsert(ctx, &database.Item{Kind: database.KindText, Content: "third"})
	if err != nil {
		t.Fatal(err)
	}

	if err := history.Copy(ctx, firstID, false); err != nil {
		t.Fatal(err)
	}
	page, err := history.List(ctx, presentation.HistoryQuery{Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 3 || page.Items[0].ID != firstID {
		t.Fatalf("after Copy order = %q, want %q first", page.Items[0].ID, firstID)
	}
	select {
	case <-changed:
	default:
		t.Fatal("Copy did not signal history refresh")
	}

	if err := history.Paste(ctx, secondID); err != nil {
		t.Fatal(err)
	}
	page, err = history.List(ctx, presentation.HistoryQuery{Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 3 || page.Items[0].ID != secondID || page.Items[1].ID != firstID || page.Items[2].ID != thirdID {
		t.Fatalf("after Paste order = [%s %s %s], want [%s %s %s]",
			page.Items[0].ID, page.Items[1].ID, page.Items[2].ID, secondID, firstID, thirdID)
	}
	select {
	case <-changed:
	default:
		t.Fatal("Paste did not signal history refresh")
	}
}
