// Package webdav implements incremental WebDAV cloud backup and bidirectional
// live clipboard text sync compatible with the HarmonyOS EcoPaste client.
package webdav

import "time"

const (
	ManifestFileName  = "manifest.json"
	SettingsFileName  = "settings.json"
	SyncStateFileName = "webdav_sync_state.json"
	LiveTextFileName  = "live_text.json"
)

// Manifest is the remote backup index stored at <remoteDir>/manifest.json.
type Manifest struct {
	Version      uint32   `json:"version"`
	AppName      string   `json:"appName"`
	AppVersion   string   `json:"appVersion"`
	LastSyncedAt string   `json:"lastSyncedAt"`
	TotalItems   int      `json:"totalItems"`
	Batches      []string `json:"batches"`
}

// Batch is one incremental backup batch uploaded to <remoteDir>/items/.
type Batch struct {
	BatchID   string       `json:"batchId"`
	CreatedAt time.Time    `json:"createdAt"`
	Items     []BatchItem  `json:"items"`
	Groups    []BatchGroup `json:"groups"`
	Apps      []BatchApp   `json:"apps"`
}

// BatchItem mirrors the cross-client clipboard item JSON shape.
type BatchItem struct {
	ID          string    `json:"id"`
	Kind        string    `json:"kind"`
	SubKind     *string   `json:"subKind,omitempty"`
	GroupID     *string   `json:"groupId,omitempty"`
	SourceAppID *string   `json:"sourceAppId,omitempty"`
	Content     string    `json:"content"`
	ContentHash string    `json:"contentHash"`
	SearchText  *string   `json:"searchText,omitempty"`
	Summary     *string   `json:"summary,omitempty"`
	FileTypes   *string   `json:"fileTypes,omitempty"`
	Size        *int64    `json:"size,omitempty"`
	Width       *int64    `json:"width,omitempty"`
	Height      *int64    `json:"height,omitempty"`
	UseCount    int64     `json:"useCount"`
	IsFavorite  bool      `json:"isFavorite"`
	IsPinned    bool      `json:"isPinned"`
	IsSensitive bool      `json:"isSensitive"`
	Note        *string   `json:"note,omitempty"`
	CreatedAt   time.Time `json:"createdAt"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

// BatchGroup mirrors the cross-client group JSON shape.
type BatchGroup struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// BatchApp mirrors the cross-client source app JSON shape.
type BatchApp struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	IconFile  *string   `json:"iconFile,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// SyncState persists incremental sync progress under config/webdav_sync_state.json.
type SyncState struct {
	LastSyncedAt      string   `json:"lastSyncedAt,omitempty"`
	SyncedImageHashes []string `json:"syncedImageHashes"`
}

// LivePayload keeps the exact 3-field wire shape shared with HarmonyOS.
type LivePayload struct {
	Text      string `json:"text"`
	Device    string `json:"device"`
	Timestamp int64  `json:"timestamp"`
}

// CopyEvent identifies a real OS copy event emitted by the desktop watcher.
type CopyEvent struct {
	ItemID    string
	EventID   string
	Timestamp int64
}
