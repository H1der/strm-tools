package strm

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

// mockDirLister 内存目录树 + 调用记录（注入延迟/错误/并发活跃数统计）
type mockDirLister struct {
	mu        sync.Mutex
	dirs      map[string][]Entry
	errs      map[string]error
	delays    map[string]time.Duration
	calls     []string
	active    int
	maxActive int
}

func (m *mockDirLister) List(ctx context.Context, path string) ([]Entry, error) {
	m.mu.Lock()
	m.calls = append(m.calls, path)
	m.active++
	if m.active > m.maxActive {
		m.maxActive = m.active
	}
	delay := m.delays[path]
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		m.active--
		m.mu.Unlock()
	}()

	if delay > 0 {
		select {
		case <-time.After(delay):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.errs[path]; err != nil {
		return nil, err
	}
	return m.dirs[path], nil
}

func (m *mockDirLister) DownloadURL(path string) string { return "http://mock" + path }

func (m *mockDirLister) callsOf(path string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for _, c := range m.calls {
		if c == path {
			n++
		}
	}
	return n
}

func noopLogf(level, format string, args ...any) {}

func testSettings() *Settings {
	return &Settings{
		VideoFormats:    map[string]bool{"mp4": true, "mkv": true},
		SubtitleFormats: map[string]bool{"srt": true},
		ImageFormats:    map[string]bool{},
		MetadataFormats: map[string]bool{},
		SizeThresholdMB: 0,
	}
}

// 目录结构：
//
//	/movies
//	├── a.mp4（视频）
//	├── b.srt（下载）
//	└── sub
//	    └── c.mp4
func buildMock() *mockDirLister {
	return &mockDirLister{
		dirs: map[string][]Entry{
			"/movies": {
				{Href: "/movies/a.mp4", Name: "a.mp4", Size: 100, IsDir: false},
				{Href: "/movies/b.srt", Name: "b.srt", Size: 10, IsDir: false},
				{Href: "/movies/sub", Name: "sub", IsDir: true},
			},
			"/movies/sub": {
				{Href: "/movies/sub/c.mp4", Name: "c.mp4", Size: 200, IsDir: false},
			},
		},
		errs:   map[string]error{},
		delays: map[string]time.Duration{},
	}
}

func traverseCfg() *ConfigForTraverse {
	return &ConfigForTraverse{
		RootPath:        "/movies",
		TargetDirectory: "/out",
		DownloadEnabled: true,
		MinInterval:     0,
		MaxInterval:     0,
		Concurrency:     4,
	}
}

// 用例 1：树结构与顺序（多级目录，条目顺序 = List 顺序，name = 解码后完整路径）
func TestTraverseTreeStructure(t *testing.T) {
	mock := buildMock()
	stats := &RunnerStats{}
	tree, err := Traverse(context.Background(), mock, "/movies", traverseCfg(),
		testSettings(), map[string]map[string]bool{}, stats, nil, map[string]bool{}, noopLogf)
	if err != nil {
		t.Fatalf("遍历失败: %v", err)
	}
	if len(tree) != 3 {
		t.Fatalf("根目录条目数 = %d，期望 3", len(tree))
	}
	if tree[0].Name != "/movies/a.mp4" || !tree[0].IsDir == false {
		t.Errorf("条目 0 异常: %+v", tree[0])
	}
	if tree[2].Name != "/movies/sub" || !tree[2].IsDir {
		t.Errorf("条目 2 应为目录: %+v", tree[2])
	}
	if len(tree[2].Children) != 1 || tree[2].Children[0].Name != "/movies/sub/c.mp4" {
		t.Errorf("子目录 Children 装配异常: %+v", tree[2].Children)
	}
}

// 用例 2：visited 去重（同一路径两次入队只遍历一次）
func TestTraverseVisitedDedup(t *testing.T) {
	mock := &mockDirLister{
		dirs: map[string][]Entry{
			"/root": {
				{Href: "/root/dup", Name: "dup", IsDir: true},
			},
			"/other": {
				{Href: "/root/dup", Name: "dup", IsDir: true}, // 别名：另一父目录下同一 href
			},
			"/root/dup": {
				{Href: "/root/dup/x.mp4", Name: "x.mp4", Size: 100, IsDir: false},
			},
		},
		errs:   map[string]error{},
		delays: map[string]time.Duration{},
	}
	stats := &RunnerStats{}
	_, err := Traverse(context.Background(), mock, "/root", traverseCfg(),
		testSettings(), map[string]map[string]bool{}, stats, nil, map[string]bool{}, noopLogf)
	if err != nil {
		t.Fatalf("遍历失败: %v", err)
	}
	if n := mock.callsOf("/root/dup"); n != 1 {
		t.Errorf("目录 /root/dup 被遍历 %d 次，期望 1", n)
	}
}

// 用例 3：stats 计数（视频/下载）
func TestTraverseStats(t *testing.T) {
	mock := buildMock()
	stats := &RunnerStats{}
	videoHits := 0
	hooks := &TraverseHooks{
		OnVideo: func(entry *Entry, localDir, remoteDir string) error {
			videoHits++
			return nil
		},
	}
	_, err := Traverse(context.Background(), mock, "/movies", traverseCfg(),
		testSettings(), map[string]map[string]bool{}, stats, hooks, map[string]bool{}, noopLogf)
	if err != nil {
		t.Fatalf("遍历失败: %v", err)
	}
	if stats.VideoFound.Load() != 2 || videoHits != 2 {
		t.Errorf("视频计数 = %d/%d，期望 2/2", stats.VideoFound.Load(), videoHits)
	}
	if stats.DownloadFound.Load() != 1 {
		t.Errorf("下载计数 = %d，期望 1", stats.DownloadFound.Load())
	}
}

// 用例 4：ctx 取消及时返回（无 hang）
func TestTraverseCancel(t *testing.T) {
	mock := buildMock()
	mock.delays["/movies"] = 10 * time.Second // List 阻塞
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		Traverse(ctx, mock, "/movies", traverseCfg(),
			testSettings(), map[string]map[string]bool{}, &RunnerStats{}, nil, map[string]bool{}, noopLogf)
		close(done)
	}()
	time.Sleep(50 * time.Millisecond)
	cancel()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("ctx 取消后 Traverse 未及时返回")
	}
}

// 用例 5：限速（每 worker 独立计时；单 worker 时第二个目录请求前等待 1 秒）
func TestTraversePacer(t *testing.T) {
	mock := buildMock()
	cfg := traverseCfg()
	cfg.Concurrency = 1 // 固定单 worker，保证两次请求落在同一限速器上
	cfg.MinInterval, cfg.MaxInterval = 1, 1
	start := time.Now()
	_, err := Traverse(context.Background(), mock, "/movies", cfg,
		testSettings(), map[string]map[string]bool{}, &RunnerStats{}, nil, map[string]bool{}, noopLogf)
	if err != nil {
		t.Fatalf("遍历失败: %v", err)
	}
	// 根 + 子目录共 2 个请求；首个请求不等待，第二个请求前等待 1 秒
	if elapsed := time.Since(start); elapsed < time.Second {
		t.Errorf("限速未生效：总耗时 %v < 1s", elapsed)
	}
}

// 用例 5b：限速是每 worker 独立的（并发 4 + 8 个子目录，总耗时 ≈ 1 秒轮次而非 8 秒串行）
func TestTraversePacerPerWorker(t *testing.T) {
	dirs := map[string][]Entry{"/m": {}}
	for i := 0; i < 8; i++ {
		p := "/m/dir" + string(rune('0'+i))
		dirs[p] = []Entry{}
		dirs["/m"] = append(dirs["/m"], Entry{Href: p, Name: "dir" + string(rune('0'+i)), IsDir: true})
	}
	mock := &mockDirLister{dirs: dirs, errs: map[string]error{}, delays: map[string]time.Duration{}}
	cfg := traverseCfg()
	cfg.RootPath = "/m"
	cfg.Concurrency = 4
	cfg.MinInterval, cfg.MaxInterval = 1, 1
	start := time.Now()
	if _, err := Traverse(context.Background(), mock, "/m", cfg,
		testSettings(), map[string]map[string]bool{}, &RunnerStats{}, nil, map[string]bool{}, noopLogf); err != nil {
		t.Fatalf("遍历失败: %v", err)
	}
	// 9 个请求 / 4 个 worker：每 worker 最多等 2 秒；串行则需 8 秒
	if elapsed := time.Since(start); elapsed > 4*time.Second {
		t.Errorf("每 worker 限速未生效：总耗时 %v > 4s", elapsed)
	}
}

// 用例 6：并发度（延迟注入 → 同时 in-flight 的 List > 1 且 ≤ N）
func TestTraverseConcurrency(t *testing.T) {
	dirs := map[string][]Entry{}
	delays := map[string]time.Duration{}
	for i := 0; i < 8; i++ {
		p := "/m/dir" + string(rune('0'+i))
		dirs[p] = []Entry{{Href: p + "/f.mp4", Name: "f.mp4", Size: 100, IsDir: false}}
		delays[p] = 200 * time.Millisecond
	}
	dirs["/m"] = []Entry{}
	for i := 0; i < 8; i++ {
		dirs["/m"] = append(dirs["/m"], Entry{Href: "/m/dir" + string(rune('0'+i)), Name: "dir" + string(rune('0'+i)), IsDir: true})
	}
	mock := &mockDirLister{dirs: dirs, errs: map[string]error{}, delays: delays}

	cfg := traverseCfg()
	cfg.RootPath = "/m"
	cfg.Concurrency = 4
	_, err := Traverse(context.Background(), mock, "/m", cfg,
		testSettings(), map[string]map[string]bool{}, &RunnerStats{}, nil, map[string]bool{}, noopLogf)
	if err != nil {
		t.Fatalf("遍历失败: %v", err)
	}
	mock.mu.Lock()
	peak := mock.maxActive
	mock.mu.Unlock()
	if peak <= 1 {
		t.Errorf("未观察到并发：峰值 in-flight List = %d", peak)
	}
	if peak > 4 {
		t.Errorf("并发超出上限：峰值 %d > 4", peak)
	}
}

// 用例 7：某目录 List 失败 → 该子树跳过、不 panic，其余目录正常
func TestTraverseErrorHandling(t *testing.T) {
	mock := buildMock()
	mock.errs["/movies/sub"] = errors.New("boom")
	stats := &RunnerStats{}
	tree, err := Traverse(context.Background(), mock, "/movies", traverseCfg(),
		testSettings(), map[string]map[string]bool{}, stats, nil, map[string]bool{}, noopLogf)
	if err != nil {
		t.Fatalf("遍历失败: %v", err)
	}
	if len(tree) != 3 {
		t.Errorf("失败目录不影响兄弟条目：根条目数 = %d", len(tree))
	}
	if len(tree[2].Children) != 0 {
		t.Errorf("失败目录的子节点应为空: %+v", tree[2].Children)
	}
}

// 用例 8：replayJob 复用规则（叶子复用、非叶子不复用、时间不一致不复用、无缓存不复用）
func TestReplayJobRules(t *testing.T) {
	mod := "2026-01-02T03:04:05Z"
	prev := []TreeEntry{
		{Name: "/m/leaf", Modified: mod, IsDir: true, Children: []TreeEntry{
			{Name: "/m/leaf/a.mp4", Size: 1, Modified: mod, IsDir: false},
			{Name: "/m/leaf/b.srt", Size: 2, Modified: mod, IsDir: false},
		}},
		{Name: "/m/branch", Modified: mod, IsDir: true, Children: []TreeEntry{
			{Name: "/m/branch/sub", IsDir: true, Modified: mod},
		}},
	}
	cached := indexCache(&prev)

	st := &traverseState{cached: cached}

	// 叶子目录 + 修改时间一致 → 复用，条目转成 Entry
	replay, ok := st.replayJob("/m/leaf", mod)
	if !ok || len(replay) != 2 {
		t.Fatalf("叶子目录应复用: ok=%v n=%d", ok, len(replay))
	}
	if replay[0].Name != "a.mp4" || replay[0].Href != "/m/leaf/a.mp4" || replay[0].IsDir {
		t.Errorf("重放条目异常: %+v", replay[0])
	}
	if replay[0].Modified.Format(time.RFC3339) != mod {
		t.Errorf("重放条目时间未还原: %v", replay[0].Modified)
	}

	// 非叶子目录 → 不复用
	if _, ok := st.replayJob("/m/branch", mod); ok {
		t.Error("非叶子目录不应复用")
	}
	// 修改时间不一致 → 不复用
	if _, ok := st.replayJob("/m/leaf", "2026-02-02T00:00:00Z"); ok {
		t.Error("修改时间不一致时不应复用")
	}
	// 缓存中不存在 → 不复用
	if _, ok := st.replayJob("/m/nope", mod); ok {
		t.Error("缓存缺失时不应复用")
	}
	// 无缓存索引 → 不复用
	empty := &traverseState{}
	if _, ok := empty.replayJob("/m/leaf", mod); ok {
		t.Error("无缓存时不应复用")
	}
}

// 用例 8b：重放条目的 Href 需要还原成 URL 编码形式（否则下载链接含未转义空格）
func TestReplayJobEscapesHref(t *testing.T) {
	mod := "2026-01-02T03:04:05Z"
	prev := []TreeEntry{
		{Name: "/m/我的 剧集", Modified: mod, IsDir: true, Children: []TreeEntry{
			{Name: "/m/我的 剧集/第 1 集.mp4", Size: 1, Modified: mod, IsDir: false},
		}},
	}
	st := &traverseState{cached: indexCache(&prev)}
	replay, ok := st.replayJob("/m/我的 剧集", mod)
	if !ok || len(replay) != 1 {
		t.Fatalf("应复用: ok=%v n=%d", ok, len(replay))
	}
	if want := "/m/%E6%88%91%E7%9A%84%20%E5%89%A7%E9%9B%86/%E7%AC%AC%201%20%E9%9B%86.mp4"; replay[0].Href != want {
		t.Errorf("Href 未按段转义: %q", replay[0].Href)
	}
	if replay[0].Name != "第 1 集.mp4" {
		t.Errorf("Name 应为解码后 basename: %q", replay[0].Name)
	}
}

// 用例 9：增量复用端到端（未变化叶子目录不发请求；目录变化后重新请求）
func TestTraverseReuseLeafDir(t *testing.T) {
	mod := "2026-01-02T03:04:05Z"
	dirs := map[string][]Entry{
		"/m": {
			{Href: "/m/show", Name: "show", IsDir: true},
		},
		"/m/show": {
			{Href: "/m/show/S01", Name: "S01", IsDir: true},
		},
		"/m/show/S01": {
			{Href: "/m/show/S01/e01.mp4", Name: "e01.mp4", Size: 100, IsDir: false},
		},
	}
	mock := &mockDirLister{dirs: dirs, errs: map[string]error{}, delays: map[string]time.Duration{}}

	// 目录列表返回的修改时间必须与缓存一致，否则不会命中复用
	mt, _ := time.Parse(time.RFC3339, mod)
	dirs["/m/show"] = []Entry{{Href: "/m/show/S01", Name: "S01", Modified: mt, IsDir: true}}

	prev := []TreeEntry{
		{Name: "/m/show", Modified: mod, IsDir: true, Children: []TreeEntry{
			{Name: "/m/show/S01", Modified: mod, IsDir: true, Children: []TreeEntry{
				{Name: "/m/show/S01/e01.mp4", Size: 100, Modified: mod, IsDir: false},
			}},
		}},
	}

	cfg := traverseCfg()
	cfg.RootPath = "/m"
	cfg.ReuseUnchanged = true
	cfg.PrevTree = &prev
	stats := &RunnerStats{}
	videoHits := 0
	hooks := &TraverseHooks{OnVideo: func(e *Entry, localDir, remoteDir string) error { videoHits++; return nil }}

	if _, err := Traverse(context.Background(), mock, "/m", cfg,
		testSettings(), map[string]map[string]bool{}, stats, hooks, map[string]bool{}, noopLogf); err != nil {
		t.Fatalf("遍历失败: %v", err)
	}

	// /m 与 /m/show 每次真实列表；/m/show/S01 为叶子且未变化 → 重放不请求
	if n := mock.callsOf("/m/show/S01"); n != 0 {
		t.Errorf("未变化叶子目录仍被请求 %d 次", n)
	}
	if stats.DirReused.Load() != 1 {
		t.Errorf("DirReused = %d，期望 1", stats.DirReused.Load())
	}
	if videoHits != 1 {
		t.Errorf("重放条目未走分类逻辑：videoHits = %d，期望 1", videoHits)
	}
}

// 用例 10：缓存中 S01 的修改时间变化 → 不再复用，重新请求
func TestTraverseReuseInvalidatedByModified(t *testing.T) {
	dirs := map[string][]Entry{
		"/m":          {{Href: "/m/show", Name: "show", IsDir: true}},
		"/m/show":     {{Href: "/m/show/S01", Name: "S01", IsDir: true}},
		"/m/show/S01": {{Href: "/m/show/S01/e02.mp4", Name: "e02.mp4", Size: 1, IsDir: false}},
	}
	mock := &mockDirLister{dirs: dirs, errs: map[string]error{}, delays: map[string]time.Duration{}}
	prev := []TreeEntry{
		{Name: "/m/show", Modified: "2026-01-01T00:00:00Z", IsDir: true, Children: []TreeEntry{
			{Name: "/m/show/S01", Modified: "2025-01-01T00:00:00Z", IsDir: true, Children: []TreeEntry{
				{Name: "/m/show/S01/e01.mp4", Size: 1, IsDir: false},
			}},
		}},
	}
	cfg := traverseCfg()
	cfg.RootPath = "/m"
	cfg.ReuseUnchanged = true
	cfg.PrevTree = &prev
	stats := &RunnerStats{}
	if _, err := Traverse(context.Background(), mock, "/m", cfg,
		testSettings(), map[string]map[string]bool{}, stats, nil, map[string]bool{}, noopLogf); err != nil {
		t.Fatalf("遍历失败: %v", err)
	}
	if n := mock.callsOf("/m/show/S01"); n != 1 {
		t.Errorf("改变后的目录应重新请求，实际 %d 次", n)
	}
	if stats.DirReused.Load() != 0 {
		t.Errorf("DirReused = %d，期望 0", stats.DirReused.Load())
	}
}
