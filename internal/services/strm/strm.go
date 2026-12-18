package strm

import (
	"context"
	"encoding/json"
	"io"
	"math/rand"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"time"
)

// Settings 脚本级配置（视频/字幕/图片/元数据格式 + 大小阈值）
type Settings struct {
	VideoFormats    map[string]bool
	SubtitleFormats map[string]bool
	ImageFormats    map[string]bool
	MetadataFormats map[string]bool
	SizeThresholdMB int
}

// Entry 目录列表条目（自 webdav 包迁入，由 DirLister 实现返回）
type Entry struct {
	Href     string // URL 编码、带 /dav 前缀的远程路径（递归与下载用）
	Name     string // 解码后的 basename
	Size     int64  // 字节
	Modified time.Time
	IsDir    bool
}

// DirLister 远程目录访问抽象（替代 *webdav.Client，由 alist 客户端实现）
type DirLister interface {
	List(ctx context.Context, path string) ([]Entry, error)
	DownloadURL(path string) string
}

// TreeEntry 目录树节点（对应原版 JSON 缓存结构）
type TreeEntry struct {
	Name     string      `json:"name"`
	Size     int64       `json:"size"`
	Modified string      `json:"modified"` // RFC3339，与原版字符串比较语义一致
	IsDir    bool        `json:"is_directory"`
	Children []TreeEntry `json:"children,omitempty"`
}

// RunnerStats 一次遍历的统计（并发安全：并发遍历下多 worker 写入）
type RunnerStats struct {
	StrmCreated   atomic.Int64
	VideoFound    atomic.Int64
	DownloadFound atomic.Int64
	Downloaded    atomic.Int64
	StrmExisting  atomic.Int64
	DirReused     atomic.Int64 // 增量复用跳过的目录数
	ListFailed    atomic.Bool  // 列表失败时本次树不完整，不能作为下一轮的缓存
}

// CacheStore 目录树缓存读写（文件缓存默认；Redis 可选接入点）
type CacheStore interface {
	Load(taskID string) (*[]TreeEntry, error)
	Save(taskID string, tree *[]TreeEntry) error
}

// FileCacheStore 文件缓存：{CONFIG_DIR}/cache/webdav_directory_cache_{task_id}.json
type FileCacheStore struct {
	CacheDir string
}

func (s *FileCacheStore) cachePath(taskID string) string {
	return filepath.Join(s.CacheDir, "webdav_directory_cache_"+taskID+".json")
}

func (s *FileCacheStore) Load(taskID string) (*[]TreeEntry, error) {
	data, err := os.ReadFile(s.cachePath(taskID))
	if err != nil {
		return nil, err
	}
	var tree []TreeEntry
	if err := json.Unmarshal(data, &tree); err != nil {
		return nil, err
	}
	return &tree, nil
}

func (s *FileCacheStore) Save(taskID string, tree *[]TreeEntry) error {
	if err := os.MkdirAll(s.CacheDir, 0o777); err != nil {
		return err
	}
	data, err := json.Marshal(tree)
	if err != nil {
		return err
	}
	return os.WriteFile(s.cachePath(taskID), data, 0o777)
}

// CompareTrees 按远端顺序比较，包括祖先时间戳未改变的子目录。
func CompareTrees(a, b *[]TreeEntry) bool {
	return a != nil && b != nil && slices.EqualFunc(*a, *b, equalEntry)
}

func equalEntry(a, b TreeEntry) bool {
	return a.Name == b.Name && a.Size == b.Size && a.Modified == b.Modified &&
		a.IsDir == b.IsDir && slices.EqualFunc(a.Children, b.Children, equalEntry)
}

// prepareOutputDir 只检查本次遍历到达的目录。索引键是当前目录下的原始文件名，
// 根目录与多级目录共用同一套规则。每个 worker 处理完目录后即可释放索引。
func prepareOutputDir(dir string, scan bool, logf func(string, string, ...any)) map[string]bool {
	info, err := os.Stat(dir)
	if os.IsNotExist(err) {
		// 父目录在分发子任务前已建好。新建成功的目录可以跳过枚举。
		if err := os.Mkdir(dir, 0o777); err == nil {
			if runtime.GOOS != "windows" {
				_ = os.Chmod(dir, 0o777)
			}
			return nil
		}
		// 任务根可以位于尚未创建的多级本地路径内。
		if err := os.MkdirAll(dir, 0o777); err != nil {
			logf("error", "创建本地目录失败 %s: %v", dir, err)
			return nil
		}
		info, err = os.Stat(dir)
	}
	if err == nil && info.IsDir() && info.Mode().Perm() != 0o777 {
		_ = os.Chmod(dir, 0o777)
	}
	if !scan {
		return nil
	}
	f, err := os.Open(dir)
	if err != nil {
		logf("error", "读取本地目录失败 %s: %v", dir, err)
		return nil
	}
	defer f.Close()
	files := make(map[string]bool)
	for {
		entries, err := f.ReadDir(512)
		for _, entry := range entries {
			if !entry.IsDir() {
				files[entry.Name()] = true
			}
		}
		if err != nil {
			if err != io.EOF {
				logf("error", "读取本地目录失败 %s: %v", dir, err)
			}
			return files
		}
	}
}

// TraverseHooks 遍历回调：isVideo → 生成 strm；isDownload → 加入下载队列；.strm → 复制入队
// （OnStrm 非 nil 时 .strm 文件走复制分支，不参与视频/下载判定——strm 复制模式专用；既有模式不传则行为不变）
type TraverseHooks struct {
	OnVideo    func(entry *Entry, localDir string, existing map[string]bool) error
	OnDownload func(entry *Entry, localDir string) error
	OnStrm     func(entry *Entry, localDir string, remoteDir string) error
}

// Pacer 单个 worker 的请求限速器：两次请求之间随机等待 [min,max] 秒。
// 每个 worker 持有独立实例 —— 全局速率 ≈ 并发数 / 平均间隔，并发数才能真正提速
// （旧实现全局共享一个 Pacer，所有 worker 排队等待，并发度被限速器抵消）。
type Pacer struct {
	min int // 秒
	max int // 秒

	started bool // 该 worker 是否已发出过请求：首个请求不等待，避免启动即睡
}

func NewPacer(min, max int) *Pacer {
	if max < min {
		max = min
	}
	return &Pacer{min: min, max: max}
}

// Wait 首次调用立即返回，之后每次随机等待 [min,max] 秒（max<=0 立即返回）；ctx 取消时提前返回。
// 非并发安全：一个实例只属于一个 worker goroutine。
func (p *Pacer) Wait(ctx context.Context) {
	if p.max <= 0 {
		return
	}
	if !p.started {
		p.started = true
		return
	}
	delay := time.Duration(rand.Intn(p.max-p.min+1)+p.min) * time.Second
	select {
	case <-time.After(delay):
	case <-ctx.Done():
	}
}

type traverseState struct {
	client   DirLister
	cfg      *ConfigForTraverse
	settings *Settings
	stats    *RunnerStats
	hooks    *TraverseHooks
	logf     func(string, string, ...any)
	cached   map[string]*TreeEntry
}

// indexCache 只索引目录节点，文件由所属目录持有。
func indexCache(tree *[]TreeEntry) map[string]*TreeEntry {
	if tree == nil {
		return nil
	}
	idx := map[string]*TreeEntry{}
	var walk func(nodes []TreeEntry)
	walk = func(nodes []TreeEntry) {
		for i := range nodes {
			n := &nodes[i]
			if !n.IsDir {
				continue
			}
			idx[n.Name] = n
			if len(n.Children) > 0 {
				walk(n.Children)
			}
		}
	}
	walk(*tree)
	return idx
}

// Traverse 一次遍历的执行入口：worker 池 + 每 worker 独立限速 + 可选增量复用。
// 树形状、条目顺序、缓存 JSON 格式与旧实现完全一致。
func Traverse(
	ctx context.Context,
	client DirLister,
	directory string,
	cfg *ConfigForTraverse,
	settings *Settings,
	stats *RunnerStats,
	hooks *TraverseHooks,
	visited map[string]bool,
	logf func(level, format string, args ...any),
) ([]TreeEntry, error) {
	if visited[directory] {
		return nil, nil
	}
	visited[directory] = true
	st := &traverseState{
		client: client, cfg: cfg, settings: settings,
		stats: stats, hooks: hooks, logf: logf,
	}
	if cfg.ReuseUnchanged {
		st.cached = indexCache(cfg.PrevTree)
	}
	n := cfg.Concurrency
	if n <= 0 {
		n = 8
	}
	jobs := make(chan dirJob)
	results := make(chan dirResult)
	for i := 0; i < min(n, 64); i++ {
		go func() {
			pacer := NewPacer(cfg.MinInterval, cfg.MaxInterval)
			for job := range jobs {
				results <- st.processDir(ctx, job, pacer)
			}
		}()
	}
	// 调度器独占待办列表、visited 和目录结果。worker 只交还一次结果，
	// 即使所有目录同时产生子任务，也始终有人接收。
	pending := []dirJob{{path: directory}}
	dirs := make(map[string][]TreeEntry)
	active := 0
	for {
		if ctx.Err() != nil {
			pending = nil
		}
		if active == 0 && len(pending) == 0 {
			break
		}
		var send chan dirJob
		var next dirJob
		if len(pending) > 0 {
			send, next = jobs, pending[0]
		}
		select {
		case send <- next:
			pending[0] = dirJob{}
			pending = pending[1:]
			active++
		case result := <-results:
			active--
			dirs[result.path] = result.entries
			for _, child := range result.children {
				if !visited[child.path] {
					visited[child.path] = true
					pending = append(pending, child)
				}
			}
		}
	}
	close(jobs)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// 各目录的切片已经按远端顺序填好，只连接切片，不复制整棵树。
	for _, entries := range dirs {
		for i := range entries {
			if entries[i].IsDir {
				entries[i].Children = dirs[entries[i].Name]
			}
		}
	}
	return dirs[decodedPath(directory)], nil
}

type dirJob struct {
	path     string
	modified string
}

type dirResult struct {
	path     string
	entries  []TreeEntry
	children []dirJob
}

func decodedPath(path string) string {
	if decoded, err := url.PathUnescape(path); err == nil {
		return decoded
	}
	return path
}

func (st *traverseState) processDir(ctx context.Context, job dirJob, pacer *Pacer) dirResult {
	dir := decodedPath(job.path)
	result := dirResult{path: dir, entries: []TreeEntry{}}
	if ctx.Err() != nil {
		return result
	}
	entries, reused := st.replayJob(dir, job.modified)
	if reused {
		st.stats.DirReused.Add(1)
		st.logf("info", "复用缓存目录（跳过请求）: %s", dir)
	} else {
		st.logf("info", "尝试遍历目录: %s", dir)
		pacer.Wait(ctx)
		if ctx.Err() != nil {
			return result
		}
		var err error
		entries, err = st.client.List(ctx, job.path)
		if err != nil {
			st.stats.ListFailed.Store(true)
			st.logf("error", "列出目录失败 %s: %v", dir, err)
			return result
		}
	}
	localRelative := strings.TrimPrefix(strings.TrimPrefix(dir, st.cfg.RootPath), "/")
	localDir := filepath.Join(st.cfg.TargetDirectory, filepath.FromSlash(localRelative))
	// 只有子目录时不枚举本地文件，常见于媒体库根和分类目录。
	scan := st.cfg.DownloadEnabled || (st.hooks != nil && st.hooks.OnVideo != nil)
	if scan {
		scan = slices.ContainsFunc(entries, func(e Entry) bool { return !e.IsDir })
	}
	existing := prepareOutputDir(localDir, scan, st.logf)
	if reused {
		result.entries = st.cached[dir].Children
	} else {
		result.entries = make([]TreeEntry, len(entries))
	}
	for i := range entries {
		if ctx.Err() != nil {
			break
		}
		f := &entries[i]
		if !reused {
			result.entries[i] = TreeEntry{
				Name: decodedPath(f.Href), Size: f.Size,
				Modified: f.Modified.Format(time.RFC3339), IsDir: f.IsDir,
			}
		}
		if f.IsDir {
			result.children = append(result.children, dirJob{path: f.Href, modified: result.entries[i].Modified})
		} else {
			st.processFile(f, localDir, dir, existing)
		}
	}
	return result
}

func (st *traverseState) processFile(f *Entry, localDir, remoteDir string, existing map[string]bool) {
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(f.Name), "."))
	switch {
	case ext == "strm" && st.hooks != nil && st.hooks.OnStrm != nil:
		if err := st.hooks.OnStrm(f, localDir, remoteDir); err != nil {
			st.logf("error", "strm 复制入队失败: %v", err)
		}
	case st.settings.VideoFormats[ext]:
		st.stats.VideoFound.Add(1)
		if st.hooks != nil && st.hooks.OnVideo != nil {
			if err := st.hooks.OnVideo(f, localDir, existing); err != nil {
				st.logf("error", "创建 .strm 失败: %v", err)
			}
		}
	case st.cfg.DownloadEnabled && (st.settings.SubtitleFormats[ext] || st.settings.ImageFormats[ext] || st.settings.MetadataFormats[ext]):
		if existing[f.Name] {
			st.logf("info", "跳过文件下载: %s（本地已存在）", f.Name)
			return
		}
		st.stats.DownloadFound.Add(1)
		st.logf("info", "找到需要下载的文件: %s", f.Name)
		if st.hooks != nil && st.hooks.OnDownload != nil {
			if err := st.hooks.OnDownload(f, localDir); err != nil {
				st.logf("error", "加入下载队列失败: %v", err)
			}
		}
	}
}

// replayJob 判断目录能否用缓存重放替代真实列表请求。
// 条件：缓存里存在同名目录节点、修改时间一致、且该缓存子树内不含子目录（叶子目录）。
// 只复用叶子目录是安全边界：父目录每次都会真实列表，新增/删除子目录必被发现；
// 叶子目录内部的文件增删会改变 alist 返回的目录 modified 时间，从而命中失败、走真实请求。
// 命中时把缓存子节点转成 Entry 供 processDir 统一走分类逻辑（生成 .strm / 下载 / 复制均不受影响）。
func (st *traverseState) replayJob(path, modified string) ([]Entry, bool) {
	if st.cached == nil {
		return nil, false
	}
	prev, ok := st.cached[path]
	if !ok || !prev.IsDir || modified == "" || prev.Modified != modified {
		return nil, false
	}
	for _, c := range prev.Children {
		if c.IsDir {
			return nil, false // 非叶子目录：不复用，避免漏掉更深层变化
		}
	}
	out := make([]Entry, 0, len(prev.Children))
	for _, c := range prev.Children {
		out = append(out, Entry{
			// 缓存里 Name 存的是解码后的完整远程路径；Href 需要还原成 URL 编码形式，
			// 否则下载链接里会带空格等未转义字符
			Href:     escapeRemotePath(c.Name),
			Name:     filepath.Base(c.Name),
			Size:     c.Size,
			Modified: parseTreeTime(c.Modified),
			IsDir:    false,
		})
	}
	return out, true
}

// escapeRemotePath 按路径段转义（与 alist 客户端的 escapePath 语义一致：分隔符保留）
func escapeRemotePath(p string) string {
	parts := strings.Split(p, "/")
	for i := range parts {
		parts[i] = url.PathEscape(parts[i])
	}
	return strings.Join(parts, "/")
}

// parseTreeTime 解析缓存里的 RFC3339 修改时间，失败回退零值
func parseTreeTime(s string) time.Time {
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t
	}
	return time.Time{}
}

// CreateStrm 生成 .strm 文件（原版 create_strm_file）
func CreateStrm(
	client DirLister,
	entry *Entry,
	settings *Settings,
	localDir string,
	existing map[string]bool,
	stats *RunnerStats,
	logf func(level, format string, args ...any),
) error {
	sizeThresholdBytes := int64(settings.SizeThresholdMB) * 1024 * 1024
	if entry.Size < sizeThresholdBytes {
		logf("info", "跳过生成 .strm 文件: %s（文件大小小于 %d MB）", entry.Name, settings.SizeThresholdMB)
		return nil
	}

	strmFileName := strings.TrimSuffix(entry.Name, filepath.Ext(entry.Name)) + ".strm"
	if existing[strmFileName] {
		// 静默跳过：剧集目录每轮都会有大量已存在文件，逐条记日志会淹没日志表并拖慢遍历
		stats.StrmExisting.Add(1)
		return nil
	}

	// .strm 内容 = alist /d/ 下载链接（原版语义：href 去 /dav 前缀）
	link := client.DownloadURL(entry.Href)
	strmPath := filepath.Join(localDir, strmFileName)
	file, err := os.OpenFile(strmPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o777)
	if err != nil {
		return err
	}
	_, err = file.WriteString(link)
	// POSIX 上补齐被 umask 过滤的权限。Windows 只区分只读位，
	// 成功以写模式打开的普通文件已经可写。
	if err == nil && runtime.GOOS != "windows" {
		_ = file.Chmod(0o777)
	}
	closeErr := file.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	stats.StrmCreated.Add(1)
	logf("info", ".strm 文件已创建: %s", strmPath)
	return nil
}

// ConfigForTraverse 遍历所需配置
type ConfigForTraverse struct {
	RootPath        string
	TargetDirectory string
	DownloadEnabled bool
	MinInterval     int
	MaxInterval     int
	Concurrency     int // worker 池大小（0 或负 → 默认 8，上限 64）

	// ReuseUnchanged 增量复用：上次缓存中该目录的修改时间与本次一致、且该目录内没有子目录（叶子目录）时，
	// 直接用缓存条目替代网络列表请求。父目录始终真实列表，所以新增/删除子目录不会被漏掉。
	// PrevTree 是上次运行保存的目录树。
	ReuseUnchanged bool
	PrevTree       *[]TreeEntry
}
