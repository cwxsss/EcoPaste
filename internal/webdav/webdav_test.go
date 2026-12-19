package webdav

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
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
