package webdav

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/ayangweb/EcoPaste/internal/atomicfile"
	"github.com/ayangweb/EcoPaste/internal/database"
	"github.com/ayangweb/EcoPaste/internal/presentation"
	"github.com/ayangweb/EcoPaste/internal/settings"
	"github.com/ayangweb/EcoPaste/internal/storage"
	"github.com/zeebo/blake3"
)

var pngSignature = []byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A}

// SyncDeps holds the runtime stores used by WebDAV backup and restore.
type SyncDeps struct {
	Store      *settings.Store
	DB         func() *database.DB
	Images     func() *storage.ImageStore
	ConfigDir  func() string
	AppVersion string
	OnRestored func()
	OnSettings func(settings.Settings)
	mu         sync.Mutex
}

// TestConnection validates the currently configured WebDAV endpoint.
func (d *SyncDeps) TestConnection(ctx context.Context) (presentation.WebDAVTestResult, error) {
	cfg := d.Store.Snapshot().WebDAV
	if strings.TrimSpace(cfg.Endpoint) == "" {
		return presentation.WebDAVTestResult{}, errors.New("WebDAV server URL is not configured")
	}
	client, err := NewClient(cfg.Endpoint, cfg.Username, cfg.Password)
	if err != nil {
		return presentation.WebDAVTestResult{}, err
	}
	if err := client.TestConnection(ctx); err != nil {
		return presentation.WebDAVTestResult{}, err
	}
	return presentation.WebDAVTestResult{Success: true, Message: "OK"}, nil
}

// SyncNow runs an incremental (or full) backup upload and records the outcome.
func (d *SyncDeps) SyncNow(ctx context.Context) (presentation.WebDAVSyncResult, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	snapshot := d.Store.Snapshot()
	if strings.TrimSpace(snapshot.WebDAV.Endpoint) == "" {
		return presentation.WebDAVSyncResult{}, errors.New("WebDAV server URL is not configured")
	}
	result, err := d.executeSync(ctx, snapshot)
	nowStr := time.Now().UTC().Format(time.RFC3339)
	if err != nil {
		d.updateStatus(nowStr, "failed", err.Error())
		return presentation.WebDAVSyncResult{}, err
	}
	d.updateStatus(nowStr, "success", "")
	return result, nil
}

func (d *SyncDeps) updateStatus(syncedAt, status, errMsg string) {
	patch := map[string]any{
		"webdav": map[string]any{
			"lastSyncAt":     syncedAt,
			"lastSyncStatus": status,
			"lastSyncError":  errMsg,
		},
	}
	if next, err := d.Store.Update(patch); err == nil && d.OnSettings != nil {
		d.OnSettings(next)
	}
}

func (d *SyncDeps) executeSync(ctx context.Context, snapshot settings.Settings) (presentation.WebDAVSyncResult, error) {
	cfg := snapshot.WebDAV
	client, err := NewClient(cfg.Endpoint, cfg.Username, cfg.Password)
	if err != nil {
		return presentation.WebDAVSyncResult{}, err
	}
	remoteDir := NormalizeDir(cfg.RemoteDir)
	itemsDir := remoteDir + "/items"
	imagesDir := remoteDir + "/resources/clipboard-images"
	for _, dir := range []string{remoteDir, itemsDir, imagesDir} {
		if err := client.EnsureDir(ctx, dir); err != nil {
			return presentation.WebDAVSyncResult{}, err
		}
	}

	// Read and validate the existing manifest before uploading any settings,
	// batches, or images. A transport error or malformed manifest must leave the
	// remote history untouched. Client.Get returns nil for an explicit 404, which
	// is the only case treated as a first-time sync.
	manifestPath := remoteDir + "/" + ManifestFileName
	existingManifest, err := client.Get(ctx, manifestPath)
	if err != nil {
		return presentation.WebDAVSyncResult{}, err
	}
	manifest, err := parseExistingManifest(existingManifest)
	if err != nil {
		return presentation.WebDAVSyncResult{}, err
	}

	state, err := d.loadState()
	if err != nil {
		return presentation.WebDAVSyncResult{}, err
	}
	now := time.Now().UTC()
	nowStr := now.Format(time.RFC3339)

	backedUpSettings := false
	if cfg.BackupSettings {
		safe := snapshot
		safe.WebDAV.Password = ""
		data, err := json.MarshalIndent(safe, "", "  ")
		if err != nil {
			return presentation.WebDAVSyncResult{}, fmt.Errorf("encode settings backup: %w", err)
		}
		if err := client.Put(ctx, remoteDir+"/"+SettingsFileName, data, "application/json"); err != nil {
			return presentation.WebDAVSyncResult{}, err
		}
		backedUpSettings = true
	}

	uploadedItems := 0
	uploadedImages := 0
	if cfg.BackupClipboard && d.DB != nil {
		db := d.DB()
		since := ""
		if cfg.Incremental && state.LastSyncedAt != "" {
			since = state.LastSyncedAt
		}
		rawItems, err := db.ListItemsSince(ctx, since)
		if err != nil {
			return presentation.WebDAVSyncResult{}, err
		}
		filtered := make([]BatchItem, 0, len(rawItems))
		for _, item := range rawItems {
			subKind := ""
			if item.SubKind != nil {
				subKind = string(*item.SubKind)
			}
			if !cfg.AllowsItem(string(item.Kind), subKind) {
				continue
			}
			filtered = append(filtered, toBatchItem(item))
			if item.Kind == database.KindImage && d.Images != nil && !slices.Contains(state.SyncedImageHashes, item.Content) {
				data, err := d.Images().Read(item.Content)
				if err == nil && len(data) > 0 {
					if err := client.Put(ctx, imagesDir+"/"+item.Content, data, "image/png"); err == nil {
						state.SyncedImageHashes = append(state.SyncedImageHashes, item.Content)
						uploadedImages++
					}
				}
			}
		}

		if len(filtered) > 0 || state.LastSyncedAt == "" {
			rawGroups, err := db.ListGroups(ctx)
			if err != nil {
				return presentation.WebDAVSyncResult{}, err
			}
			rawApps, err := db.ListApps(ctx)
			if err != nil {
				return presentation.WebDAVSyncResult{}, err
			}
			batchID := "batch_" + now.Format("20060102_150405")
			batchFile := batchID + ".json"
			batch := Batch{
				BatchID:   batchID,
				CreatedAt: now,
				Items:     filtered,
				Groups:    toBatchGroups(rawGroups),
				Apps:      toBatchApps(rawApps),
			}
			batchData, err := json.Marshal(batch)
			if err != nil {
				return presentation.WebDAVSyncResult{}, fmt.Errorf("encode WebDAV batch: %w", err)
			}
			if err := client.Put(ctx, itemsDir+"/"+batchFile, batchData, "application/json"); err != nil {
				return presentation.WebDAVSyncResult{}, err
			}
			uploadedItems = len(filtered)

			manifest.AppVersion = d.AppVersion
			if !slices.Contains(manifest.Batches, batchFile) {
				manifest.Batches = append(manifest.Batches, batchFile)
			}
			manifest.LastSyncedAt = nowStr
			manifest.TotalItems += uploadedItems
			manifestData, err := json.MarshalIndent(manifest, "", "  ")
			if err != nil {
				return presentation.WebDAVSyncResult{}, fmt.Errorf("encode WebDAV manifest: %w", err)
			}
			if err := client.Put(ctx, manifestPath, manifestData, "application/json"); err != nil {
				return presentation.WebDAVSyncResult{}, err
			}
		}
	}

	state.LastSyncedAt = nowStr
	if err := d.saveState(state); err != nil {
		return presentation.WebDAVSyncResult{}, err
	}
	return presentation.WebDAVSyncResult{
		UploadedItems:    uploadedItems,
		UploadedImages:   uploadedImages,
		BackedUpSettings: backedUpSettings,
		SyncedAt:         nowStr,
	}, nil
}

func parseExistingManifest(data []byte) (Manifest, error) {
	if data == nil {
		return Manifest{Version: 1, AppName: "EcoPaste"}, nil
	}
	var manifest Manifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return Manifest{}, fmt.Errorf("parse existing WebDAV manifest: %w", err)
	}
	if manifest.Version == 0 {
		return Manifest{}, errors.New("parse existing WebDAV manifest: missing version")
	}
	return manifest, nil
}

// Restore downloads remote manifest batches, images, and non-WebDAV settings.
func (d *SyncDeps) Restore(ctx context.Context) (presentation.WebDAVRestoreResult, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	cfg := d.Store.Snapshot().WebDAV
	if strings.TrimSpace(cfg.Endpoint) == "" {
		return presentation.WebDAVRestoreResult{}, errors.New("WebDAV server URL is not configured")
	}
	client, err := NewClient(cfg.Endpoint, cfg.Username, cfg.Password)
	if err != nil {
		return presentation.WebDAVRestoreResult{}, err
	}
	remoteDir := NormalizeDir(cfg.RemoteDir)
	manifestData, err := client.Get(ctx, remoteDir+"/"+ManifestFileName)
	if err != nil {
		return presentation.WebDAVRestoreResult{}, err
	}
	if len(manifestData) == 0 {
		return presentation.WebDAVRestoreResult{}, errors.New("no backup manifest found on WebDAV server")
	}
	var manifest Manifest
	if err := json.Unmarshal(manifestData, &manifest); err != nil {
		return presentation.WebDAVRestoreResult{}, fmt.Errorf("parse WebDAV manifest: %w", err)
	}

	db := d.DB()
	itemsDir := remoteDir + "/items"
	imagesDir := remoteDir + "/resources/clipboard-images"
	restoredItems := 0
	restoredImages := 0

	for _, batchFile := range manifest.Batches {
		if !isSafeSingleName(batchFile) {
			continue
		}
		batchData, err := client.Get(ctx, itemsDir+"/"+batchFile)
		if err != nil || len(batchData) == 0 {
			continue
		}
		var batch Batch
		if err := json.Unmarshal(batchData, &batch); err != nil {
			continue
		}
		for _, group := range batch.Groups {
			_ = db.InsertOrIgnoreGroup(ctx, database.Group{
				ID: group.ID, Name: group.Name, CreatedAt: group.CreatedAt, UpdatedAt: group.UpdatedAt,
			})
		}
		for _, app := range batch.Apps {
			_ = db.InsertOrIgnoreApp(ctx, database.App{
				ID: app.ID, Name: app.Name, IconFile: app.IconFile, CreatedAt: app.CreatedAt, UpdatedAt: app.UpdatedAt,
			})
		}
		for _, item := range batch.Items {
			subKind := ""
			if item.SubKind != nil {
				subKind = *item.SubKind
			}
			if !cfg.AllowsItem(item.Kind, subKind) {
				continue
			}
			if item.Kind == string(database.KindImage) && d.Images != nil && isValidImageName(item.Content) {
				originPath := d.Images().OriginPath(item.Content)
				if _, err := os.Stat(originPath); os.IsNotExist(err) {
					imgBytes, err := client.Get(ctx, imagesDir+"/"+item.Content)
					if err == nil && isValidBackupImage(item.Content, imgBytes) {
						if _, err := d.Images().StorePNG(imgBytes); err == nil {
							restoredImages++
						}
					}
				}
			}
			dbItem := fromBatchItem(item)
			if inserted, err := db.InsertOrIgnoreItem(ctx, &dbItem); err == nil && inserted {
				restoredItems++
			}
		}
	}

	restoredSettings := false
	if remoteSettingsData, err := client.Get(ctx, remoteDir+"/"+SettingsFileName); err == nil && len(remoteSettingsData) > 0 {
		var patch map[string]any
		if err := json.Unmarshal(remoteSettingsData, &patch); err == nil {
			delete(patch, "webdav")
			if next, err := d.Store.Update(patch); err == nil {
				restoredSettings = true
				if d.OnSettings != nil {
					d.OnSettings(next)
				}
			}
		}
	}

	if d.OnRestored != nil {
		d.OnRestored()
	}
	return presentation.WebDAVRestoreResult{
		RestoredItems:    restoredItems,
		RestoredImages:   restoredImages,
		RestoredSettings: restoredSettings,
	}, nil
}

func (d *SyncDeps) statePath() string {
	return filepath.Join(d.ConfigDir(), SyncStateFileName)
}

func (d *SyncDeps) loadState() (SyncState, error) {
	path := d.statePath()
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return SyncState{}, nil
	}
	if err != nil {
		return SyncState{}, fmt.Errorf("read WebDAV sync state: %w", err)
	}
	var state SyncState
	_ = json.Unmarshal(data, &state)
	return state, nil
}

func (d *SyncDeps) saveState(state SyncState) error {
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return fmt.Errorf("encode WebDAV sync state: %w", err)
	}
	return atomicfile.WriteFile(d.statePath(), data, 0o644)
}

func isSafeSingleName(name string) bool {
	return name != "" && name != "." && name != ".." && !strings.ContainsAny(name, `/\`)
}

func isValidImageName(name string) bool {
	if !isSafeSingleName(name) {
		return false
	}
	digest, ok := strings.CutSuffix(name, ".png")
	if !ok || len(digest) < 2 {
		return false
	}
	for _, b := range []byte(digest) {
		if !((b >= '0' && b <= '9') || (b >= 'a' && b <= 'f') || (b >= 'A' && b <= 'F')) {
			return false
		}
	}
	return true
}

func isValidBackupImage(name string, data []byte) bool {
	if !isValidImageName(name) || !bytes.HasPrefix(data, pngSignature) {
		return false
	}
	digest := strings.TrimSuffix(name, ".png")
	if len(digest) == 64 {
		sum := blake3.Sum256(data)
		return strings.EqualFold(digest, fmt.Sprintf("%x", sum))
	}
	return true
}

func toBatchItem(item database.Item) BatchItem {
	var sub *string
	if item.SubKind != nil {
		s := string(*item.SubKind)
		sub = &s
	}
	return BatchItem{
		ID: item.ID, Kind: string(item.Kind), SubKind: sub, GroupID: item.GroupID,
		SourceAppID: item.SourceAppID, Content: item.Content, ContentHash: item.ContentHash,
		SearchText: item.SearchText, Summary: item.Summary, FileTypes: item.FileTypes,
		Size: item.Size, Width: item.Width, Height: item.Height, UseCount: item.UseCount,
		IsFavorite: item.IsFavorite, IsPinned: item.IsPinned, IsSensitive: item.IsSensitive,
		Note: item.Note, CreatedAt: item.CreatedAt, UpdatedAt: item.UpdatedAt,
	}
}

func fromBatchItem(item BatchItem) database.Item {
	var sub *database.SubKind
	if item.SubKind != nil {
		s := database.SubKind(*item.SubKind)
		sub = &s
	}
	return database.Item{
		ID: item.ID, Kind: database.Kind(item.Kind), SubKind: sub, GroupID: item.GroupID,
		SourceAppID: item.SourceAppID, Content: item.Content, ContentHash: item.ContentHash,
		SearchText: item.SearchText, Summary: item.Summary, FileTypes: item.FileTypes,
		Size: item.Size, Width: item.Width, Height: item.Height, UseCount: item.UseCount,
		IsFavorite: item.IsFavorite, IsPinned: item.IsPinned, IsSensitive: item.IsSensitive,
		Note: item.Note, CreatedAt: item.CreatedAt, UpdatedAt: item.UpdatedAt,
	}
}

func toBatchGroups(groups []database.Group) []BatchGroup {
	out := make([]BatchGroup, len(groups))
	for i, g := range groups {
		out[i] = BatchGroup{ID: g.ID, Name: g.Name, CreatedAt: g.CreatedAt, UpdatedAt: g.UpdatedAt}
	}
	return out
}

func toBatchApps(apps []database.App) []BatchApp {
	out := make([]BatchApp, len(apps))
	for i, a := range apps {
		out[i] = BatchApp{ID: a.ID, Name: a.Name, IconFile: a.IconFile, CreatedAt: a.CreatedAt, UpdatedAt: a.UpdatedAt}
	}
	return out
}
