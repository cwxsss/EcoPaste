package webdav

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/ayangweb/EcoPaste/internal/database"
	"github.com/ayangweb/EcoPaste/internal/settings"
)

func TestClientURLAndErrorFormatting(t *testing.T) {
	client, err := NewClient("https://dav.example.com/remote", "user", "pass")
	if err != nil {
		t.Fatalf("NewClient failed: %v", err)
	}
	got, err := client.buildURL("/EcoPaste/manifest.json")
	if err != nil {
		t.Fatalf("buildURL failed: %v", err)
	}
	if got != "https://dav.example.com/remote/EcoPaste/manifest.json" {
		t.Fatalf("unexpected URL: %s", got)
	}
	if _, err := NewClient("   ", "u", "p"); err == nil {
		t.Fatal("empty endpoint should fail")
	}
	msg := FormatHTTPError(http.StatusInternalServerError, "<!DOCTYPE HTML><html><title>500</title></html>")
	if strings.Contains(msg, "<html") || !strings.Contains(msg, "HTTP 500") {
		t.Fatalf("HTML should be stripped: %s", msg)
	}
}

func TestClientTestConnectionRejectsNonWebDAVResponses(t *testing.T) {
	for _, status := range []int{http.StatusNotFound, http.StatusMethodNotAllowed, http.StatusInternalServerError} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "PROPFIND" {
					t.Errorf("expected PROPFIND, got %s", r.Method)
				}
				w.WriteHeader(status)
				_, _ = w.Write([]byte("failure"))
			}))
			defer server.Close()

			client, err := NewClient(server.URL, "", "")
			if err != nil {
				t.Fatalf("NewClient failed: %v", err)
			}
			if err := client.TestConnection(context.Background()); err == nil {
				t.Fatalf("status %d must fail connection test", status)
			}
		})
	}
}

func TestClientAuthenticationErrorIsClassified(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer server.Close()

	client, err := NewClient(server.URL, "", "")
	if err != nil {
		t.Fatalf("NewClient failed: %v", err)
	}
	err = client.TestConnection(context.Background())
	if !errors.Is(err, ErrAuthentication) {
		t.Fatalf("expected authentication error, got %v", err)
	}
}

func TestClientGetTreatsOnly404AsMissing(t *testing.T) {
	for _, status := range []int{http.StatusNotFound, http.StatusInternalServerError} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(status)
				_, _ = w.Write([]byte("response"))
			}))
			defer server.Close()

			client, err := NewClient(server.URL, "", "")
			if err != nil {
				t.Fatalf("NewClient failed: %v", err)
			}
			data, err := client.Get(context.Background(), "manifest.json")
			if status == http.StatusNotFound {
				if err != nil || data != nil {
					t.Fatalf("404 must be treated as missing, data=%q err=%v", data, err)
				}
				return
			}
			if err == nil {
				t.Fatal("non-404 response must fail")
			}
		})
	}
}

func TestAuthenticationBackoffAllowsCorrectedCredentials(t *testing.T) {
	serverURL := "https://dav.example.test"
	cfg := settings.WebDAV{Enabled: true, Endpoint: serverURL, Username: "user", Password: "old"}
	var backoff authenticationBackoff
	backoff.pause(cfg)
	if backoff.allowed(cfg) {
		t.Fatal("same credentials must remain blocked")
	}
	cfg.Password = "new"
	if !backoff.allowed(cfg) {
		t.Fatal("changed credentials must clear the automatic retry block")
	}
}

func TestLiveSyncPausesFailedLoginAndResumesAfterDirectoryChange(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path == "/work/live_text.json" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.WriteHeader(http.StatusForbidden)
	}))
	defer server.Close()
	store, err := settings.Open(filepath.Join(t.TempDir(), settings.FileName))
	if err != nil {
		t.Fatal(err)
	}
	patch := func(fields map[string]any) {
		if _, err := store.Update(map[string]any{"webdav": fields}); err != nil {
			t.Fatal(err)
		}
	}
	patch(map[string]any{"enabled": true, "endpoint": server.URL, "syncText": true, "username": "user"})
	live := NewLiveSync(store, nil, func(context.Context, string) error { return nil })
	ctx := context.Background()
	if err := live.PullOnce(ctx); err != nil || calls.Load() != 0 {
		t.Fatal("incomplete credentials were sent")
	}
	patch(map[string]any{"password": "fixture"})
	if err := live.PullOnce(ctx); !errors.Is(err, ErrAuthentication) {
		t.Fatal("expected denied request")
	}
	if err := live.PullOnce(ctx); err != nil || calls.Load() != 1 {
		t.Fatal("retried denied request immediately")
	}
	patch(map[string]any{"remoteDir": "/work/"})
	if err := live.PullOnce(ctx); err != nil || calls.Load() != 2 {
		t.Fatal("corrected directory remained blocked")
	}
}

func TestParseExistingManifestProtectsRemoteHistory(t *testing.T) {
	missing, err := parseExistingManifest(nil)
	if err != nil || missing.Version != 1 || len(missing.Batches) != 0 {
		t.Fatalf("missing manifest should initialize a new manifest: %+v, %v", missing, err)
	}

	existing, err := parseExistingManifest([]byte(`{"version":1,"appName":"EcoPaste","batches":["batch_1.json"],"totalItems":1}`))
	if err != nil || len(existing.Batches) != 1 || existing.Batches[0] != "batch_1.json" {
		t.Fatalf("existing manifest history was not preserved: %+v, %v", existing, err)
	}
	for _, data := range [][]byte{[]byte{}, []byte(`{"version":`)} {
		if _, err := parseExistingManifest(data); err == nil {
			t.Fatalf("malformed manifest %q must stop sync", data)
		}
	}
}

func TestExecuteSyncStopsBeforeStateWriteOnMalformedManifest(t *testing.T) {
	var puts int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case "PROPFIND":
			w.WriteHeader(http.StatusMultiStatus)
		case http.MethodGet:
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"version":`))
		case http.MethodPut:
			puts++
			w.WriteHeader(http.StatusCreated)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	defer server.Close()

	dir := t.TempDir()
	store, err := settings.Open(filepath.Join(dir, settings.FileName))
	if err != nil {
		t.Fatalf("open settings: %v", err)
	}
	if _, err := store.Update(map[string]any{
		"webdav": map[string]any{
			"endpoint":        server.URL,
			"backupClipboard": false,
			"backupSettings":  true,
		},
	}); err != nil {
		t.Fatalf("configure WebDAV: %v", err)
	}

	deps := &SyncDeps{Store: store, ConfigDir: func() string { return dir }}
	if _, err := deps.executeSync(context.Background(), store.Snapshot()); err == nil {
		t.Fatal("malformed manifest must abort sync")
	}
	if puts != 0 {
		t.Fatalf("sync wrote %d remote files after malformed manifest", puts)
	}
	if _, err := deps.loadState(); err != nil {
		t.Fatalf("read sync state: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, SyncStateFileName)); !os.IsNotExist(err) {
		t.Fatalf("sync cursor must not be written, stat err=%v", err)
	}
}

func TestLiveSyncPushPullRoundTrip(t *testing.T) {
	var (
		mu    sync.Mutex
		files = map[string][]byte{}
	)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.Method {
		case http.MethodPut:
			body, _ := io.ReadAll(r.Body)
			files[r.URL.Path] = body
			w.WriteHeader(http.StatusCreated)
		case http.MethodGet:
			data, ok := files[r.URL.Path]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			_, _ = w.Write(data)
		default:
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer server.Close()

	dir := t.TempDir()
	store, err := settings.Open(filepath.Join(dir, settings.FileName))
	if err != nil {
		t.Fatalf("open settings: %v", err)
	}
	if _, err := store.Update(map[string]any{
		"webdav": map[string]any{
			"enabled":   true,
			"endpoint":  server.URL,
			"remoteDir": "/EcoPaste/",
			"syncText":  true,
		},
	}); err != nil {
		t.Fatalf("update settings: %v", err)
	}

	db, err := database.Open(filepath.Join(dir, "clipboard.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer db.Close()

	ctx := context.Background()
	item := &database.Item{Kind: database.KindText, Content: "from desktop"}
	id, _, err := db.Upsert(ctx, item)
	if err != nil {
		t.Fatalf("upsert: %v", err)
	}

	var applied []string
	live := NewLiveSync(store, func() *database.DB { return db }, func(_ context.Context, text string) error {
		applied = append(applied, text)
		return nil
	})

	if err := live.pushOne(ctx, CopyEvent{ItemID: id, EventID: "evt-1", Timestamp: 100}); err != nil {
		t.Fatalf("pushOne: %v", err)
	}
	var pushed LivePayload
	if err := json.Unmarshal(files["/EcoPaste/live_text.json"], &pushed); err != nil {
		t.Fatalf("decode pushed payload: %v", err)
	}
	if pushed.Device != "desktop" || pushed.Text != "from desktop" || pushed.Timestamp != 100 {
		t.Fatalf("unexpected pushed payload: %+v", pushed)
	}

	// Simulate HarmonyOS writing a newer text payload.
	files["/EcoPaste/live_text.json"], _ = json.Marshal(LivePayload{
		Text: "from harmony", Device: "harmony", Timestamp: 200,
	})
	if err := live.PullOnce(ctx); err != nil {
		t.Fatalf("PullOnce: %v", err)
	}
	if len(applied) != 1 || applied[0] != "from harmony" {
		t.Fatalf("expected harmony text applied once, got %v", applied)
	}
	// Pulling again with the same timestamp must not re-apply.
	if err := live.PullOnce(ctx); err != nil {
		t.Fatalf("second PullOnce: %v", err)
	}
	if len(applied) != 1 {
		t.Fatalf("duplicate pull applied: %v", applied)
	}
}

func TestSyncNowAppendsToExistingHistoryAndOmitsPassword(t *testing.T) {
	var mu sync.Mutex
	files := map[string][]byte{
		"/work/manifest.json": []byte(`{"version":1,"appName":"EcoPaste","totalItems":8,"batches":["a.json","b.json"]}`),
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		user, password, ok := r.BasicAuth()
		if !ok || user != "test" || password != "fixture" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.Method {
		case "PROPFIND":
			w.WriteHeader(http.StatusMultiStatus)
		case http.MethodGet:
			data, ok := files[r.URL.Path]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			_, _ = w.Write(data)
		case http.MethodPut:
			files[r.URL.Path], _ = io.ReadAll(r.Body)
			w.WriteHeader(http.StatusCreated)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	defer server.Close()
	dir := t.TempDir()
	store, err := settings.Open(filepath.Join(dir, settings.FileName))
	if err != nil {
		t.Fatal(err)
	}
	_, err = store.Update(map[string]any{"webdav": map[string]any{
		"endpoint": server.URL, "username": "test", "password": "fixture", "remoteDir": "/work/",
		"backupClipboard": true, "backupSettings": true, "syncText": true, "incremental": true,
	}})
	if err != nil {
		t.Fatal(err)
	}
	db, err := database.Open(filepath.Join(dir, "clipboard.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	if _, _, err := db.Upsert(ctx, &database.Item{Kind: database.KindText, Content: "sample"}); err != nil {
		t.Fatal(err)
	}
	deps := SyncDeps{Store: store, DB: func() *database.DB { return db }, ConfigDir: func() string { return dir }, AppVersion: "2.0.0"}
	result, err := deps.SyncNow(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if result.UploadedItems != 1 || !result.BackedUpSettings || store.Snapshot().WebDAV.LastSyncStatus != "success" {
		t.Fatal("missing backup or success status")
	}
	mu.Lock()
	defer mu.Unlock()
	var index Manifest
	if err := json.Unmarshal(files["/work/manifest.json"], &index); err != nil {
		t.Fatal(err)
	}
	if index.TotalItems != 9 || len(index.Batches) != 3 || index.Batches[0] != "a.json" || index.Batches[1] != "b.json" || len(files["/work/items/"+index.Batches[2]]) == 0 {
		t.Fatal("remote index lost previous history or new batch")
	}
	var remote settings.Settings
	if err := json.Unmarshal(files["/work/settings.json"], &remote); err != nil {
		t.Fatal(err)
	}
	if remote.WebDAV.Password != "" || store.Snapshot().WebDAV.Password != "fixture" {
		t.Fatal("cloud redaction changed or leaked local credentials")
	}
}
