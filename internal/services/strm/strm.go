package strm

import (
	"context"
	"encoding/json"
	"io/fs"
	"math/rand"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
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
	Href     string    // URL 编码、带 /dav 前缀的远程路径（递归与下载用）
	Name     string    // 解码后的 basename
	Size     int64     // 字节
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
	Name      string      `json:"name"`
	Size      int64       `json:"size"`
	Modified  string      `json:"modified"` // RFC3339，与原版字符串比较语义一致
	IsDir     bool        `json:"is_directory"`
	Children  []TreeEntry `json:"children,omitempty"`
}

// RunnerStats 一次遍历的统计（并发安全：并发遍历下多 worker 写入）
type RunnerStats struct {
	StrmCreated   atomic.Int64
	VideoFound    atomic.Int64
	DownloadFound atomic.Int64
	Downloaded    atomic.Int64
	StrmExisting  atomic.Int64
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
	data, err := json.MarshalIndent(tree, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(s.cachePath(taskID), data, 0o777)
}

// CompareTrees 比较两个目录树（原版 compare_directory_trees 语义）
func CompareTrees(a, b *[]TreeEntry) bool {
	if a == nil || b == nil || len(*a) != len(*b) {
		return false
	}
	for i := range *a {
		ta, tb := (*a)[i], (*b)[i]
		if ta.Name != tb.Name || ta.Size != tb.Size || ta.Modified != tb.Modified {
			return false
		}
	}
	return true
}

// BuildLocalTree 扫描本地目录：记录 .strm 及待下载文件（原版 build_local_directory_tree）
func BuildLocalTree(localRoot string, settings *Settings) (map[string]map[string]bool, error) {
	localTree := map[string]map[string]bool{}
	err := filepath.WalkDir(localRoot, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, relErr := filepath.Rel(localRoot, p)
		if relErr != nil {
			return nil
		}
		dir := filepath.Dir(rel)
		ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(d.Name()), "."))
		need := strings.HasSuffix(strings.ToLower(d.Name()), ".strm") ||
			settings.SubtitleFormats[ext] || settings.ImageFormats[ext] || settings.MetadataFormats[ext]
		if !need {
			return nil
		}
		if localTree[dir] == nil {
			localTree[dir] = map[string]bool{}
		}
		localTree[dir][d.Name()] = true
		return nil
	})
	return localTree, err
}

// TraverseHooks 遍历回调：isVideo → 生成 strm；isDownload → 加入下载队列；.strm → 复制入队
// （OnStrm 非 nil 时 .strm 文件走复制分支，不参与视频/下载判定——strm 复制模式专用；既有模式不传则行为不变）
type TraverseHooks struct {
	OnVideo    func(entry *Entry, localDir string, remoteDir string) error
	OnDownload func(entry *Entry, localDir string) error
	OnStrm     func(entry *Entry, localDir string, remoteDir string) error
}

// Pacer 目录级全局限速器：所有 worker 共享一个实例（全局请求速率受限，与并发度解耦）
type Pacer struct {
	min int // 秒
	max int // 秒
}

func NewPacer(min, max int) *Pacer {
	if max < min {
		max = min
	}
	return &Pacer{min: min, max: max}
}

// Wait 随机等待 [min,max] 秒（max<=0 立即返回）；ctx 取消时提前返回
func (p *Pacer) Wait(ctx context.Context) {
	if p.max <= 0 {
		return
	}
	delay := time.Duration(rand.Intn(p.max-p.min+1)+p.min) * time.Second
	select {
	case <-time.After(delay):
	case <-ctx.Done():
	}
}

// traverseState 一次遍历的并发状态：visited 去重与 dirTree 装配均需互斥
type traverseState struct {
	mu      sync.Mutex
	visited map[string]bool // 按 href 去重（与原实现一致）
	dirTree map[string][]TreeEntry // 键 = 解码后的目录路径（entry.Name 语义）
}

// Traverse 并发遍历远程目录并生成 .strm / 投递下载任务（worker 池 BFS + 目录级全局限速）。
// 树的形状与每条目录的条目顺序与旧串行实现一致（缓存 JSON 格式不变）。
func Traverse(
	ctx context.Context,
	client DirLister,
	directory string,
	cfg *ConfigForTraverse,
	settings *Settings,
	localTree map[string]map[string]bool,
	stats *RunnerStats,
	hooks *TraverseHooks,
	visited map[string]bool,
	logf func(level, format string, args ...any),
) ([]TreeEntry, error) {
	st := &traverseState{visited: visited, dirTree: map[string][]TreeEntry{}}
	st.mu.Lock()
	if st.visited[directory] {
		st.mu.Unlock()
		return nil, nil
	}
	st.visited[directory] = true
	st.mu.Unlock()

	n := cfg.Concurrency
	if n <= 0 {
		n = 8
	}
	if n > 64 {
		n = 64
	}

	jobs := make(chan string, 4096)
	var wg sync.WaitGroup
	pacer := NewPacer(cfg.MinInterval, cfg.MaxInterval)

	wg.Add(1)
	jobs <- directory

	for i := 0; i < n; i++ {
		go func() {
			for dir := range jobs {
				st.processDir(ctx, client, dir, cfg, settings, localTree, stats, hooks, jobs, &wg, pacer, logf)
				wg.Done()
			}
		}()
	}
	wg.Wait()
	close(jobs)

	decodedRoot, _ := url.PathUnescape(directory)
	return st.assembleRoot(decodedRoot), nil
}

// processDir 处理一个目录：限速 + 列表请求 + 条目分发（子目录去重入队）
func (st *traverseState) processDir(
	ctx context.Context,
	client DirLister,
	dir string,
	cfg *ConfigForTraverse,
	settings *Settings,
	localTree map[string]map[string]bool,
	stats *RunnerStats,
	hooks *TraverseHooks,
	jobs chan string,
	wg *sync.WaitGroup,
	pacer *Pacer,
	logf func(level, format string, args ...any),
) {
	decodedDir, _ := url.PathUnescape(dir)
	logf("info", "尝试遍历目录: %s", decodedDir)

	pacer.Wait(ctx)

	entries, err := client.List(ctx, dir)
	if err != nil {
		logf("error", "列出目录失败 %s: %v", decodedDir, err)
		return // 目录及其子树跳过（与旧串行语义一致）
	}

	// 本地相对路径 = 远程路径去掉 rootpath 前缀
	localRelative := strings.TrimPrefix(decodedDir, cfg.RootPath)
	localRelative = strings.TrimPrefix(localRelative, "/")
	localDir := filepath.Join(cfg.TargetDirectory, filepath.FromSlash(localRelative))
	if err := os.MkdirAll(localDir, 0o777); err == nil {
		_ = os.Chmod(localDir, 0o777)
	}

	tree := make([]TreeEntry, 0, len(entries))
	for _, f := range entries {
		// 原版语义：缓存树 name = URL 解码后的完整远程路径
		decodedFull := f.Href
		if d, err := url.PathUnescape(f.Href); err == nil {
			decodedFull = d
		}
		entry := TreeEntry{
			Name:     decodedFull,
			Size:     f.Size,
			Modified: f.Modified.Format(time.RFC3339),
			IsDir:    f.IsDir,
		}

		if f.IsDir {
			st.mu.Lock()
			dup := st.visited[f.Href]
			if !dup {
				st.visited[f.Href] = true
			}
			st.mu.Unlock()
			if dup {
				// 已遍历过（路径别名等边缘场景）：条目保留、无子节点，与原实现一致
				tree = append(tree, entry)
				continue
			}
			wg.Add(1)
			select {
			case jobs <- f.Href:
			case <-ctx.Done():
				wg.Done() // 取消时丢弃该任务
			}
		} else {
			ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(f.Name), "."))
			if ext == "strm" && hooks != nil && hooks.OnStrm != nil {
				// strm 复制模式：.strm 全量入队（不参与 SizeThresholdMB 大小阈值与 DownloadEnabled 判定）
				if err := hooks.OnStrm(&f, localDir, decodedDir); err != nil {
					logf("error", "strm 复制入队失败: %v", err)
				}
			} else if settings.VideoFormats[ext] {
				stats.VideoFound.Add(1)
				logf("info", "找到视频文件: %s", f.Name)
				if hooks != nil && hooks.OnVideo != nil {
					if err := hooks.OnVideo(&f, localDir, decodedDir); err != nil {
						logf("error", "创建 .strm 失败: %v", err)
					}
				}
			} else if cfg.DownloadEnabled &&
				(settings.SubtitleFormats[ext] || settings.ImageFormats[ext] || settings.MetadataFormats[ext]) {
				// 本地已存在则跳过
				relDir, _ := filepath.Rel(cfg.TargetDirectory, localDir)
				relDir = filepath.ToSlash(relDir)
				if relDir == "." {
					relDir = ""
				}
				if localTree[relDir] != nil && localTree[relDir][filepath.Base(f.Name)] {
					logf("info", "跳过文件下载: %s（本地已存在）", f.Name)
					continue
				}
				stats.DownloadFound.Add(1)
				logf("info", "找到需要下载的文件: %s", f.Name)
				if hooks != nil && hooks.OnDownload != nil {
					if err := hooks.OnDownload(&f, localDir); err != nil {
						logf("error", "加入下载队列失败: %v", err)
					}
				}
			}
		}
		tree = append(tree, entry)
	}

	st.mu.Lock()
	st.dirTree[decodedDir] = tree
	st.mu.Unlock()
}

// assembleRoot 从 dirTree 装配根树：子目录 Children 按解码路径查找，条目顺序与 List 一致
func (st *traverseState) assembleRoot(root string) []TreeEntry {
	var assemble func(dir string) []TreeEntry
	assemble = func(dir string) []TreeEntry {
		st.mu.Lock()
		entries := st.dirTree[dir]
		st.mu.Unlock()
		out := make([]TreeEntry, 0, len(entries))
		for _, e := range entries {
			if e.IsDir {
				e.Children = assemble(e.Name)
			}
			out = append(out, e)
		}
		return out
	}
	return assemble(root)
}

// CreateStrm 生成 .strm 文件（原版 create_strm_file）
func CreateStrm(
	client DirLister,
	entry *Entry,
	settings *Settings,
	localDir string,
	localTree map[string]map[string]bool,
	targetDirectory string,
	stats *RunnerStats,
	logf func(level, format string, args ...any),
) error {
	sizeThresholdBytes := int64(settings.SizeThresholdMB) * 1024 * 1024
	if entry.Size < sizeThresholdBytes {
		logf("info", "跳过生成 .strm 文件: %s（文件大小小于 %d MB）", entry.Name, settings.SizeThresholdMB)
		return nil
	}

	// 本地相对路径
	relDir, _ := filepath.Rel(targetDirectory, localDir)
	relDir = filepath.ToSlash(relDir)
	if relDir == "." {
		relDir = ""
	}
	strmFileName := strings.TrimSuffix(entry.Name, filepath.Ext(entry.Name)) + ".strm"
	if localTree[relDir] != nil && localTree[relDir][strmFileName] {
		logf("info", "跳过生成 .strm 文件（本地已存在）: %s", filepath.Join(localDir, strmFileName))
		stats.StrmExisting.Add(1)
		return nil
	}

	// .strm 内容 = alist /d/ 下载链接（原版语义：href 去 /dav 前缀）
	link := client.DownloadURL(entry.Href)
	strmPath := filepath.Join(localDir, strmFileName)
	if err := os.WriteFile(strmPath, []byte(link), 0o777); err != nil {
		return err
	}
	_ = os.Chmod(strmPath, 0o777)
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
}
