// Package bench exercises the same runner, SQLite log writer, file cache and
// HTTP client as a manually triggered generation task.
package bench

import (
	"bufio"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"runtime/pprof"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"strm-tools/internal/config"
	"strm-tools/internal/database"
	"strm-tools/internal/models"
	"strm-tools/internal/services/runner"
	"strm-tools/internal/services/strm"
	"strm-tools/internal/util"
)

type library struct {
	videos, perDir   int
	layout           string
	delay            time.Duration
	changed          atomic.Bool
	lists, downloads atomic.Int64
}

const root = "/media"
const stamp = "2026-01-01T00:00:00Z"
const newer = "2026-01-02T00:00:00Z"

func (l *library) flat() bool  { return l.layout == "flat" || l.layout == "paced" }
func (l *library) leaves() int { return (l.videos + l.perDir - 1) / l.perDir }
func (l *library) parent() string {
	if l.layout == "shallow" {
		return root
	}
	return root + "/Shows"
}
func (l *library) folder(i int) string { return fmt.Sprintf("Season %06d", i) }
func video(i int) string               { return fmt.Sprintf("EP %06d [正片].mkv", i) }
func (l *library) extra() int          { return max(1, l.videos/100) }
func (l *library) dir(i int) string {
	if l.flat() {
		return root
	}
	return l.parent() + "/" + l.folder(i)
}

type remoteItem struct {
	Name     string `json:"name"`
	Size     int64  `json:"size"`
	IsDir    bool   `json:"is_dir"`
	Modified string `json:"modified"`
}

// Compute just the requested page, including for the half-million-file case.
func (l *library) page(p string, page, limit int) []remoteItem {
	count := 0
	var item func(int) remoteItem
	date := stamp
	if l.changed.Load() {
		date = newer
	}
	switch {
	case !l.flat() && p == root && l.parent() != root:
		count = 1
		item = func(i int) remoteItem { return remoteItem{Name: "Shows", IsDir: true, Modified: date} }
	case !l.flat() && p == l.parent():
		count = l.leaves()
		item = func(i int) remoteItem {
			mt := stamp
			if l.changed.Load() && i < l.extra() {
				mt = newer
			}
			return remoteItem{Name: l.folder(i), IsDir: true, Modified: mt}
		}
	default:
		leaf, start, base := 0, 0, l.videos
		if !l.flat() {
			if _, err := fmt.Sscanf(path.Base(p), "Season %06d", &leaf); err != nil || p != l.dir(leaf) {
				return nil
			}
			start = leaf * l.perDir
			base = min(l.perDir, l.videos-start)
		}
		count = base
		if l.changed.Load() {
			if l.flat() {
				count += l.extra()
			} else if leaf < l.extra() {
				count++
			}
		}
		if l.layout == "paced" {
			count += base
		}
		item = func(i int) remoteItem {
			if l.layout == "paced" && i >= base && i < base*2 {
				return remoteItem{Name: strings.TrimSuffix(video(i-base), ".mkv") + ".srt", Size: 8, Modified: stamp}
			}
			id := start + i
			if !l.flat() && i >= base {
				id = l.videos + leaf
			}
			if l.layout == "paced" && i >= base*2 {
				id = i - base
			}
			return remoteItem{Name: video(id), Size: 200 << 20, Modified: stamp}
		}
	}
	start := (page - 1) * limit
	var result []remoteItem
	for i := start; i < min(start+limit, count); i++ {
		result = append(result, item(i))
	}
	return result
}

func (l *library) serve(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/d/") {
		l.downloads.Add(1)
		fmt.Fprint(w, "subtitle")
		return
	}
	if r.URL.Path != "/api/fs/list" || r.Header.Get("Authorization") != "fixture" {
		http.Error(w, "unexpected request", 400)
		return
	}
	var q struct {
		Path    string
		Page    int
		PerPage int `json:"per_page"`
		Refresh bool
	}
	if err := json.NewDecoder(r.Body).Decode(&q); err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	l.lists.Add(1)
	if l.delay > 0 {
		time.Sleep(l.delay)
	}
	content := l.page(q.Path, max(1, q.Page), min(100, max(1, q.PerPage)))
	json.NewEncoder(w).Encode(map[string]any{"code": 200, "data": map[string]any{"content": content, "total": 0}})
}

func check(t testing.TB, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
func envInt(b testing.TB, name string, fallback int) int {
	if os.Getenv(name) == "" {
		return fallback
	}
	v, err := strconv.Atoi(os.Getenv(name))
	check(b, err)
	return v
}

func (l *library) verify(b testing.TB, out, serverURL string) (int, string) {
	b.Helper()
	h := sha256.New()
	total := l.videos
	if l.changed.Load() {
		total += l.extra()
	}
	expected := 0
	for i := 0; i < total; i++ {
		leaf := i / l.perDir
		if i >= l.videos {
			leaf = i - l.videos
		}
		dir := l.dir(leaf)
		rel := strings.TrimPrefix(dir, root)
		name := strings.TrimSuffix(video(i), ".mkv")
		local := filepath.Join(out, filepath.FromSlash(rel), name)
		data, err := os.ReadFile(local + ".strm")
		check(b, err)
		parts := strings.Split(dir+"/"+video(i), "/")
		for k := range parts {
			parts[k] = url.PathEscape(parts[k])
		}
		want := "/d" + strings.Join(parts, "/")
		if string(data) != serverURL+want {
			b.Fatalf("unexpected link for %s: %q", name, data)
		}
		fmt.Fprintf(h, "%s/%s.strm\x00%s\n", rel, name, want)
		expected++
		if l.layout == "paced" && i < l.videos {
			sub, err := os.ReadFile(local + ".srt")
			check(b, err)
			if string(sub) != "subtitle" {
				b.Fatal("bad subtitle data")
			}
			fmt.Fprintf(h, "%s/%s.srt\x00%s\n", rel, name, sub)
			expected++
		}
	}
	count := 0
	check(b, filepath.WalkDir(out, func(_ string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			count++
		}
		return err
	}))
	if count != expected {
		b.Fatalf("files=%d want %d", count, expected)
	}
	return count, fmt.Sprintf("%x", h.Sum(nil))
}

// One iteration is a lifecycle with three individually timed runs. Run with
// -benchtime=1x. Input creation, verification and resource-sampler handshakes
// are outside each measured interval.
func BenchmarkGeneration(b *testing.B) {
	l := &library{videos: envInt(b, "STRM_BENCH_VIDEOS", 1000), perDir: 10, layout: os.Getenv("STRM_BENCH_LAYOUT"), delay: time.Duration(envInt(b, "STRM_BENCH_LATENCY_MS", 0)) * time.Millisecond}
	if l.videos <= 0 {
		b.Fatal("positive video count required")
	}
	server := httptest.NewServer(http.HandlerFunc(l.serve))
	defer server.Close()
	in := bufio.NewReader(os.Stdin)
	marker := func(prefix, stage string) {
		if os.Getenv("STRM_BENCH_SAMPLE") != "" {
			fmt.Printf("PERF_%s %s\n", prefix, stage)
			_, err := in.ReadString('\n')
			check(b, err)
		}
	}
	for trial := 0; trial < b.N; trial++ {
		l.changed.Store(false)
		cfg := &config.Config{ConfigDir: b.TempDir(), DSN: "bench.db", SecretKey: "benchmark-only"}
		out := filepath.Join(cfg.ConfigDir, "output")
		check(b, os.Mkdir(out, 0755))
		db, err := database.Init(cfg)
		check(b, err)
		token, err := util.Encrypt(cfg.SecretKey, "fixture")
		check(b, err)
		eng := models.Engine{Name: "fixture", URL: server.URL, TokenEnc: token}
		check(b, db.Create(&eng).Error)
		task := models.Task{ID: "benchmark", Name: "benchmark", EngineID: eng.ID, RootPath: root, TargetDirectory: out, TaskMode: "strm_creation", UpdateMode: "full", Concurrency: 8}
		if l.layout == "paced" {
			task.DownloadEnabled = true
			task.DownloadMinInterval = 1
			task.DownloadMaxInterval = 1
		}
		check(b, db.Create(&task).Error)
		r := runner.New(db, cfg)
		for _, stage := range []string{"full", "unchanged", "add_1pct"} {
			if stage == "unchanged" {
				check(b, db.Model(&task).Update("update_mode", "incremental").Error)
			}
			l.changed.Store(stage == "add_1pct")
			l.lists.Store(0)
			l.downloads.Store(0)
			runtime.GC()
			var before, after runtime.MemStats
			var profile *os.File
			if os.Getenv("STRM_BENCH_PROFILE_STAGE") == stage {
				profile, err = os.Create(os.Getenv("STRM_BENCH_PROFILE"))
				check(b, err)
				check(b, pprof.StartCPUProfile(profile))
			}
			marker("BEGIN", stage)
			runtime.ReadMemStats(&before)
			start := time.Now()
			id := r.Run(task.ID)
			elapsed := time.Since(start)
			runtime.ReadMemStats(&after)
			marker("END", stage)
			if profile != nil {
				pprof.StopCPUProfile()
				check(b, profile.Close())
			}
			var run models.TaskRun
			check(b, db.First(&run, id).Error)
			if run.Status != "success" {
				b.Fatalf("run status=%s %s", run.Status, run.Error)
			}
			files, digest := l.verify(b, out, server.URL)
			var created, logErrors int64
			check(b, db.Model(&models.Log{}).Where("run_id = ? AND message LIKE ?", id, ".strm 文件已创建:%").Count(&created).Error)
			check(b, db.Model(&models.Log{}).Where("run_id = ? AND level = ?", id, "error").Count(&logErrors).Error)
			if logErrors != 0 {
				b.Fatalf("%d error logs", logErrors)
			}
			cache := strm.FileCacheStore{CacheDir: filepath.Join(cfg.ConfigDir, "cache")}
			tree, err := cache.Load(task.ID)
			check(b, err)
			var countFiles func([]strm.TreeEntry) int
			countFiles = func(nodes []strm.TreeEntry) int {
				n := 0
				for _, node := range nodes {
					if node.IsDir {
						n += countFiles(node.Children)
					} else {
						n++
					}
				}
				return n
			}
			row := map[string]any{
				"stage": stage, "videos": l.videos, "layout": l.layout,
				"latency_ms":  l.delay.Milliseconds(),
				"ms":          float64(elapsed.Microseconds()) / 1000,
				"alloc_bytes": after.TotalAlloc - before.TotalAlloc,
				"gc":          after.NumGC - before.NumGC,
				"list_http":   l.lists.Load(), "download_http": l.downloads.Load(),
				"created": created, "files": files,
				"cache_files": countFiles(*tree), "sha256": digest,
			}
			data, err := json.Marshal(row)
			check(b, err)
			fmt.Printf("PERF_RESULT %s\n", data)
		}
		sqlDB, err := db.DB()
		check(b, err)
		check(b, sqlDB.Close())
	}
}
