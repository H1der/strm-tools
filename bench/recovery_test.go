package bench

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"strm-tools/internal/config"
	"strm-tools/internal/database"
	"strm-tools/internal/models"
	"strm-tools/internal/services/runner"
	"strm-tools/internal/services/strm"
	"strm-tools/internal/util"
)

// A changed leaf under an unchanged ancestor must be retried after a list
// failure. Keep the previous complete tree available to the validator.
func TestGenerationCacheRecovery(t *testing.T) {
	var stage atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var q struct {
			Path string
			Page int
		}
		if err := json.NewDecoder(r.Body).Decode(&q); err != nil {
			t.Error(err)
			return
		}
		var entries []remoteItem
		if q.Page == 1 {
			switch q.Path {
			case root:
				entries = []remoteItem{{Name: "shows", IsDir: true, Modified: stamp}}
			case root + "/shows":
				date := stamp
				if stage.Load() > 0 {
					date = newer
				}
				entries = []remoteItem{{Name: "series", IsDir: true, Modified: date}}
			case root + "/shows/series":
				if stage.Load() == 1 {
					json.NewEncoder(w).Encode(map[string]any{"code": 403, "message": "fixture failure"})
					return
				}
				name := "old.mkv"
				if stage.Load() == 2 {
					name = "renamed.mkv"
				}
				entries = []remoteItem{{Name: name, Size: 200 << 20, Modified: stamp}}
			}
		}
		json.NewEncoder(w).Encode(map[string]any{"code": 200, "data": map[string]any{"content": entries}})
	}))
	defer server.Close()
	cfg := &config.Config{ConfigDir: t.TempDir(), DSN: "test.db", SecretKey: "fixture"}
	db, err := database.Init(cfg)
	check(t, err)
	sqlDB, err := db.DB()
	check(t, err)
	defer sqlDB.Close()
	token, err := util.Encrypt(cfg.SecretKey, "fixture")
	check(t, err)
	eng := models.Engine{URL: server.URL, TokenEnc: token}
	check(t, db.Create(&eng).Error)
	out := filepath.Join(cfg.ConfigDir, "nested", "out")
	task := models.Task{ID: "recovery", RootPath: root, EngineID: eng.ID, TargetDirectory: out, UpdateMode: "incremental"}
	check(t, db.Create(&task).Error)
	run := runner.New(db, cfg)
	cache := strm.FileCacheStore{CacheDir: filepath.Join(cfg.ConfigDir, "cache")}
	file := filepath.Join(cache.CacheDir, "webdav_directory_cache_recovery.json")
	run.Run(task.ID)
	original, err := cache.Load(task.ID)
	check(t, err)
	legacy, err := json.MarshalIndent(original, "", "  ")
	check(t, err)
	check(t, os.WriteFile(file, legacy, 0600))
	stage.Store(1)
	run.Run(task.ID)
	preserved, err := os.ReadFile(file)
	check(t, err)
	if !bytes.Equal(legacy, preserved) {
		t.Fatal("incomplete traversal replaced the cache")
	}
	stage.Store(2)
	run.Run(task.ID)
	tree, err := cache.Load(task.ID)
	check(t, err)
	leaf := (*tree)[0].Children[0].Children
	if len(leaf) != 1 || leaf[0].Name != "/media/shows/series/renamed.mkv" {
		t.Fatalf("stale tree %v", leaf)
	}
	for _, name := range []string{"old", "renamed"} {
		data, err := os.ReadFile(filepath.Join(out, "shows", "series", name+".strm"))
		check(t, err)
		if string(data) != server.URL+"/d/media/shows/series/"+name+".mkv" {
			t.Fatalf("unexpected link %q", data)
		}
	}
	check(t, os.WriteFile(file, []byte("{"), 0600))
	run.Run(task.ID)
	recovered, err := cache.Load(task.ID)
	check(t, err)
	if !strm.CompareTrees(tree, recovered) {
		t.Fatal("corrupt cache not rebuilt")
	}
}
