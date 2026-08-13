package strmcopy

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"strm-tools/internal/config"
	"strm-tools/internal/models"
	"strm-tools/internal/util"

	"github.com/glebarez/sqlite"
	"github.com/google/uuid"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

// fakeOpenlist 假 openlist 引擎：/api/fs/list 分页（钳制页大小，模拟服务端）+ /d/ 匿名直链下载。
// 目录内容与文件内容可动态修改，用于模拟远端增删。
type fakeOpenlist struct {
	mu       sync.Mutex
	dirs     map[string][]fakeEntry // path -> 目录条目（当前状态）
	files    map[string]string      // /d/ 路径 -> 文件内容
	dlHits   map[string]int         // /d/ 路径 -> GET 次数
	pageSize int                    // 服务端钳制的页大小（客户端 per_page=1000 不生效）
	failAuth bool                   // 模拟令牌无效：/api/fs/list 全部返回 401
}

type fakeEntry struct {
	Name  string
	IsDir bool
	Size  int64
}

func newFakeOpenlist(pageSize int) *fakeOpenlist {
	return &fakeOpenlist{
		dirs:     map[string][]fakeEntry{},
		files:    map[string]string{},
		dlHits:   map[string]int{},
		pageSize: pageSize,
	}
}

// setFile 注册文件内容，并保证目录条目存在（同名已存在则只更新大小，避免与 setDir 重复）
func (f *fakeOpenlist) setFile(path, name string, size int64, content string) {
	entries := f.dirs[path]
	found := false
	for i := range entries {
		if entries[i].Name == name {
			entries[i].Size = size
			found = true
			break
		}
	}
	if !found {
		f.dirs[path] = append(entries, fakeEntry{Name: name, Size: size})
	}
	f.files["/d"+path+"/"+name] = content
}

func (f *fakeOpenlist) removeFile(path, name string) {
	entries := f.dirs[path]
	for i, e := range entries {
		if e.Name == name {
			f.dirs[path] = append(entries[:i], entries[i+1:]...)
			break
		}
	}
	delete(f.files, "/d"+path+"/"+name)
}

func (f *fakeOpenlist) setDir(path string, entries ...fakeEntry) {
	f.dirs[path] = entries
}

func (f *fakeOpenlist) hits(path string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.dlHits[path]
}

func (f *fakeOpenlist) handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/d/") {
			// /d/ 匿名直链（不认 token，与播放器访问 .strm 的行为一致）
			f.mu.Lock()
			f.dlHits[r.URL.Path]++
			content, ok := f.files[r.URL.Path]
			f.mu.Unlock()
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			_, _ = w.Write([]byte(content))
			return
		}
		if r.Method == http.MethodPost && r.URL.Path == "/api/fs/list" {
			f.mu.Lock()
			fail := f.failAuth
			f.mu.Unlock()
			if fail {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"code":401,"message":"token is invalidated","data":null}`))
				return
			}
			var body struct {
				Path string `json:"path"`
				Page int    `json:"page"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body.Page < 1 {
				body.Page = 1
			}
			f.mu.Lock()
			entries := append([]fakeEntry{}, f.dirs[body.Path]...)
			f.mu.Unlock()
			// 服务端钳制页大小：content 为空即终止（客户端不信任 total，见 spec §3）
			start := (body.Page - 1) * f.pageSize
			if start > len(entries) {
				start = len(entries)
			}
			end := start + f.pageSize
			if end > len(entries) {
				end = len(entries)
			}
			content := make([]map[string]any, 0, end-start)
			for _, e := range entries[start:end] {
				content = append(content, map[string]any{
					"name":     e.Name,
					"is_dir":   e.IsDir,
					"size":     e.Size,
					"modified": "2026-08-13T00:00:00Z",
				})
			}
			w.Header().Set("Content-Type", "application/json")
			resp, _ := json.Marshal(map[string]any{
				"code": 200, "message": "success",
				"data": map[string]any{"content": content, "total": len(entries)},
			})
			_, _ = w.Write(resp)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	})
}

// newTestDB 初始化内存 SQLite + 默认设置行（strmcopy 运行需要）
func newTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "test.db")), &gorm.Config{
		Logger: gormlogger.Default.LogMode(gormlogger.Silent),
	})
	if err != nil {
		t.Fatalf("初始化测试数据库失败: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("获取底层连接池失败: %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.AutoMigrate(
		&models.User{}, &models.Engine{}, &models.Config{}, &models.Settings{},
		&models.Task{}, &models.TaskRun{}, &models.Log{}, &models.InvalidTree{},
	); err != nil {
		t.Fatalf("迁移测试数据库失败: %v", err)
	}
	db.Create(&models.Settings{
		VideoFormats: "mp4,mkv,avi", SubtitleFormats: "srt",
		ImageFormats: "jpg", MetadataFormats: "nfo", SizeThresholdMB: 100,
	})
	return db
}

// createEngineTask 造引擎 + strm_copy 任务，返回任务
func createEngineTask(t *testing.T, db *gorm.DB, cfg *config.Config, baseURL, targetDir string, syncDelete bool) models.Task {
	t.Helper()
	token, err := util.Encrypt(cfg.SecretKey, "fake-token")
	if err != nil {
		t.Fatalf("加密测试令牌失败: %v", err)
	}
	eng := models.Engine{Name: "fake-openlist", URL: baseURL, Username: "tester", TokenEnc: token}
	if err := db.Create(&eng).Error; err != nil {
		t.Fatal(err)
	}
	task := models.Task{
		ID:              uuid.NewString(),
		Name:            "复制任务",
		TaskMode:        "strm_copy",
		EngineID:        eng.ID,
		RootPath:        "/movies",
		TargetDirectory: targetDir,
		Concurrency:     4,
		SyncDelete:      syncDelete,
	}
	if err := db.Create(&task).Error; err != nil {
		t.Fatal(err)
	}
	return task
}

// runMessages 收集某次运行的全部日志文本
func runMessages(t *testing.T, db *gorm.DB, taskID string, runID uint) []string {
	t.Helper()
	var logs []models.Log
	if err := db.Where("task_id = ? AND run_id = ?", taskID, runID).Order("id ASC").Find(&logs).Error; err != nil {
		t.Fatal(err)
	}
	out := make([]string, 0, len(logs))
	for _, l := range logs {
		out = append(out, l.Message)
	}
	return out
}

func hasMsg(msgs []string, substr string) bool {
	for _, m := range msgs {
		if strings.Contains(m, substr) {
			return true
		}
	}
	return false
}

func readRun(t *testing.T, db *gorm.DB, taskID string) models.TaskRun {
	t.Helper()
	var r models.TaskRun
	if err := db.Where("task_id = ?", taskID).Order("id DESC").First(&r).Error; err != nil {
		t.Fatal(err)
	}
	return r
}

// TestRunCopySkipOverwrite 全链路：遍历（含分页）→ 复制 → 跳过 → 覆盖（AC2/AC3）
// 远端树：/movies/a.strm、/movies/sub/b.strm、/movies/sub/c.STRM（大写扩展名）、
//
//	/movies/movie.mp4（视频，不复制）、/movies/sub/note.txt（其他文件，不复制）
func TestRunCopySkipOverwrite(t *testing.T) {
	fake := newFakeOpenlist(2) // 页大小钳制为 2：/movies 3 条 → 2 页，验证分页终止
	fake.setDir("/movies",
		fakeEntry{Name: "movie.mp4", Size: 1000},
		fakeEntry{Name: "a.strm", Size: 14},
		fakeEntry{Name: "sub", IsDir: true},
	)
	fake.setDir("/movies/sub",
		fakeEntry{Name: "b.strm", Size: 14},
		fakeEntry{Name: "c.STRM", Size: 14},
		fakeEntry{Name: "note.txt", Size: 5},
	)
	fake.setFile("/movies", "a.strm", 14, "strm-content-a")
	fake.setFile("/movies/sub", "b.strm", 14, "strm-content-b")
	fake.setFile("/movies/sub", "c.STRM", 14, "strm-content-c")
	srv := httptest.NewServer(fake.handler())
	t.Cleanup(srv.Close)

	db := newTestDB(t)
	cfg := &config.Config{ConfigDir: t.TempDir(), SecretKey: "test-secret-key"}
	svc := New(db, cfg)
	out := t.TempDir()
	task := createEngineTask(t, db, cfg, srv.URL, out, false)

	// 第一次运行：3 个 .strm 全部复制
	runID := svc.Run(task.ID)
	if runID == 0 {
		t.Fatal("第一次运行未创建 TaskRun")
	}
	run := readRun(t, db, task.ID)
	if run.Status != "success" {
		t.Fatalf("运行状态 = %s，期望 success（error: %s）", run.Status, run.Error)
	}
	for path, want := range map[string]string{
		filepath.Join(out, "a.strm"):        "strm-content-a",
		filepath.Join(out, "sub", "b.strm"): "strm-content-b",
		filepath.Join(out, "sub", "c.STRM"): "strm-content-c",
	} {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Errorf("缺少复制文件 %s: %v", path, err)
			continue
		}
		if string(data) != want {
			t.Errorf("%s 内容 = %q，期望 %q", path, data, want)
		}
	}
	for _, notWant := range []string{filepath.Join(out, "movie.mp4"), filepath.Join(out, "sub", "note.txt")} {
		if _, err := os.Stat(notWant); err == nil {
			t.Errorf("不应复制非 .strm 文件: %s", notWant)
		}
	}
	if fake.hits("/d/movies/a.strm") != 1 || fake.hits("/d/movies/sub/b.strm") != 1 || fake.hits("/d/movies/sub/c.STRM") != 1 {
		t.Errorf("首次运行每个 .strm 应各下载 1 次，实际 %+v", fake.dlHits)
	}
	if !hasMsg(runMessages(t, db, task.ID, runID), "共找到 3 个远程 .strm，新建 3 个，跳过 0 个，失败 0 个") {
		t.Errorf("首次运行统计日志不符: %v", runMessages(t, db, task.ID, runID))
	}

	// 第二次运行：本地 a.strm 大小被改 → 覆盖；b.strm / c.STRM 大小相等 → 跳过
	if err := os.WriteFile(filepath.Join(out, "a.strm"), []byte("x"), 0o777); err != nil {
		t.Fatal(err)
	}
	runID2 := svc.Run(task.ID)
	run2 := readRun(t, db, task.ID)
	if run2.Status != "success" {
		t.Fatalf("第二次运行状态 = %s，期望 success（error: %s）", run2.Status, run2.Error)
	}
	if fake.hits("/d/movies/a.strm") != 2 {
		t.Errorf("a.strm 大小变化应重新下载，请求次数 = %d，期望 2", fake.hits("/d/movies/a.strm"))
	}
	if fake.hits("/d/movies/sub/b.strm") != 1 || fake.hits("/d/movies/sub/c.STRM") != 1 {
		t.Errorf("大小相等的 .strm 不应重复下载，实际 %+v", fake.dlHits)
	}
	data, _ := os.ReadFile(filepath.Join(out, "a.strm"))
	if string(data) != "strm-content-a" {
		t.Errorf("a.strm 覆盖后内容 = %q，期望 %q", data, "strm-content-a")
	}
	if !hasMsg(runMessages(t, db, task.ID, runID2), "共找到 3 个远程 .strm，新建 1 个，跳过 2 个，失败 0 个") {
		t.Errorf("第二次运行统计日志不符: %v", runMessages(t, db, task.ID, runID2))
	}
}

// TestRunSyncDelete 同步删除开关：默认关保留 → 开删除 + 空目录清理 → 关恢复仅新增（AC4）
func TestRunSyncDelete(t *testing.T) {
	fake := newFakeOpenlist(10)
	fake.setDir("/movies",
		fakeEntry{Name: "a.strm", Size: 14},
		fakeEntry{Name: "sub", IsDir: true},
	)
	fake.setDir("/movies/sub",
		fakeEntry{Name: "b.strm", Size: 14},
	)
	fake.setFile("/movies", "a.strm", 14, "strm-content-a")
	fake.setFile("/movies/sub", "b.strm", 14, "strm-content-b")
	srv := httptest.NewServer(fake.handler())
	t.Cleanup(srv.Close)

	db := newTestDB(t)
	cfg := &config.Config{ConfigDir: t.TempDir(), SecretKey: "test-secret-key"}
	svc := New(db, cfg)
	out := t.TempDir()
	task := createEngineTask(t, db, cfg, srv.URL, out, false)

	// 首次运行：SyncDelete=false（默认）→ 两个都复制
	if runID := svc.Run(task.ID); runID == 0 {
		t.Fatal("首次运行未创建 TaskRun")
	}
	if _, err := os.Stat(filepath.Join(out, "a.strm")); err != nil {
		t.Fatalf("a.strm 应已复制: %v", err)
	}
	if _, err := os.Stat(filepath.Join(out, "sub", "b.strm")); err != nil {
		t.Fatalf("b.strm 应已复制: %v", err)
	}

	// 远端删除 b.strm → 默认开关下本地保留
	fake.removeFile("/movies/sub", "b.strm")
	if runID := svc.Run(task.ID); runID == 0 {
		t.Fatal("第二次运行未创建 TaskRun")
	}
	if _, err := os.Stat(filepath.Join(out, "sub", "b.strm")); err != nil {
		t.Errorf("SyncDelete=false 时远端删除的 b.strm 应保留: %v", err)
	}

	// 开启 SyncDelete → 运行结束删除 b.strm，sub 空目录被清理，a.strm 保留
	db.Model(&task).Update("sync_delete", true)
	runID3 := svc.Run(task.ID)
	msgs := runMessages(t, db, task.ID, runID3)
	if _, err := os.Stat(filepath.Join(out, "sub", "b.strm")); err == nil {
		t.Error("SyncDelete=true 时远端已删除的 b.strm 应被删除")
	}
	if _, err := os.Stat(filepath.Join(out, "sub")); err == nil {
		t.Error("删除后产生的空目录 sub 应被清理")
	}
	if _, err := os.Stat(filepath.Join(out, "a.strm")); err != nil {
		t.Errorf("远端仍存在的 a.strm 不应被删除: %v", err)
	}
	if !hasMsg(msgs, "删除本地多余 .strm 1 个") {
		t.Errorf("删除统计日志不符: %v", msgs)
	}

	// 再关闭 SyncDelete → 恢复仅新增：手动放入的 stray.strm 保留
	db.Model(&task).Update("sync_delete", false)
	if err := os.WriteFile(filepath.Join(out, "stray.strm"), []byte("stray"), 0o777); err != nil {
		t.Fatal(err)
	}
	if runID := svc.Run(task.ID); runID == 0 {
		t.Fatal("第四次运行未创建 TaskRun")
	}
	if _, err := os.Stat(filepath.Join(out, "stray.strm")); err != nil {
		t.Errorf("SyncDelete=false 时本地多余 stray.strm 应保留: %v", err)
	}
}

// TestRunHardFailures 硬失败：令牌无效 / 引擎不可达 → TaskRun=failed 且错误文案明确（AC5）
func TestRunHardFailures(t *testing.T) {
	db := newTestDB(t)
	cfg := &config.Config{ConfigDir: t.TempDir(), SecretKey: "test-secret-key"}
	svc := New(db, cfg)
	out := t.TempDir()

	// 用例 1：令牌无效（/api/fs/list 返回 401）
	fake := newFakeOpenlist(10)
	fake.setDir("/movies", fakeEntry{Name: "a.strm", Size: 14})
	fake.failAuth = true
	srv := httptest.NewServer(fake.handler())
	task1 := createEngineTask(t, db, cfg, srv.URL, out, false)
	runID := svc.Run(task1.ID)
	run := readRun(t, db, task1.ID)
	if run.Status != "failed" {
		t.Fatalf("令牌无效应 failed，实际 %s", run.Status)
	}
	if !strings.Contains(run.Error, "令牌无效") || !strings.Contains(run.Error, "远程路径列表失败") {
		t.Errorf("失败文案不明确: %q", run.Error)
	}
	_ = runID

	// 用例 2：引擎不可达（服务已关闭）
	dead := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	deadURL := dead.URL
	dead.Close()
	task2 := createEngineTask(t, db, cfg, deadURL, out, false)
	svc.Run(task2.ID)
	run2 := readRun(t, db, task2.ID)
	if run2.Status != "failed" {
		t.Fatalf("引擎不可达应 failed，实际 %s", run2.Status)
	}
	if !strings.Contains(run2.Error, "远程路径列表失败") {
		t.Errorf("失败文案不明确: %q", run2.Error)
	}
}

// TestRunSingleFileFailureKeepsSuccess 单文件下载失败（远端 404）→ 失败计数 + 日志，任务整体 success（AC5）
func TestRunSingleFileFailureKeepsSuccess(t *testing.T) {
	fake := newFakeOpenlist(10)
	fake.setDir("/movies",
		fakeEntry{Name: "good.strm", Size: 14},
		fakeEntry{Name: "missing.strm", Size: 14},
	)
	fake.setFile("/movies", "good.strm", 14, "strm-content-good")
	// missing.strm 无 files 内容 → /d/ 返回 404
	srv := httptest.NewServer(fake.handler())
	t.Cleanup(srv.Close)

	db := newTestDB(t)
	cfg := &config.Config{ConfigDir: t.TempDir(), SecretKey: "test-secret-key"}
	svc := New(db, cfg)
	out := t.TempDir()
	task := createEngineTask(t, db, cfg, srv.URL, out, false)

	runID := svc.Run(task.ID)
	if runID == 0 {
		t.Fatal("运行未创建 TaskRun")
	}
	run := readRun(t, db, task.ID)
	if run.Status != "success" {
		t.Fatalf("单文件失败不应使任务失败，状态 = %s（error: %s）", run.Status, run.Error)
	}
	if _, err := os.Stat(filepath.Join(out, "good.strm")); err != nil {
		t.Errorf("未失败文件应正常复制: %v", err)
	}
	if _, err := os.Stat(filepath.Join(out, "missing.strm")); err == nil {
		t.Error("失败下载不应残留半成品文件")
	}
	if !hasMsg(runMessages(t, db, task.ID, runID), "共找到 2 个远程 .strm，新建 1 个，跳过 0 个，失败 1 个") {
		t.Errorf("失败计数统计不符: %v", runMessages(t, db, task.ID, runID))
	}
}

// TestRunDuplicateSkip 同一任务运行中再次触发 → 防重跳过（不建新 TaskRun）
func TestRunDuplicateSkip(t *testing.T) {
	fake := newFakeOpenlist(10)
	fake.setDir("/movies", fakeEntry{Name: "a.strm", Size: 14})
	fake.setFile("/movies", "a.strm", 14, "strm-content-a")
	srv := httptest.NewServer(fake.handler())
	t.Cleanup(srv.Close)

	db := newTestDB(t)
	cfg := &config.Config{ConfigDir: t.TempDir(), SecretKey: "test-secret-key"}
	svc := New(db, cfg)
	task := createEngineTask(t, db, cfg, srv.URL, t.TempDir(), false)

	svc.mu.Lock()
	svc.running[task.ID] = true // 模拟运行中
	svc.mu.Unlock()
	if runID := svc.Run(task.ID); runID != 0 {
		t.Errorf("防重触发应返回 0，实际 %d", runID)
	}
	var count int64
	db.Model(&models.TaskRun{}).Where("task_id = ?", task.ID).Count(&count)
	if count != 0 {
		t.Errorf("防重跳过时不应创建 TaskRun，实际 %d 条", count)
	}
	svc.mu.Lock()
	delete(svc.running, task.ID)
	svc.mu.Unlock()
}
