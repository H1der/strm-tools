package strm

import (
	"context"
	"encoding/json"
	"io/fs"
	"math/rand"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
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

// RunnerStats 一次遍历的统计
type RunnerStats struct {
	StrmCreated   int
	VideoFound    int
	DownloadFound int
	Downloaded    int
	StrmExisting  int
}

// CacheStore 目录树缓存读写（文件缓存默认；Redis 可选接入点）
type CacheStore interface {
	Load(configID uint) (*[]TreeEntry, error)
	Save(configID uint, tree *[]TreeEntry) error
}

// FileCacheStore 文件缓存：{CONFIG_DIR}/cache/webdav_directory_cache_{config_id}.json
type FileCacheStore struct {
	CacheDir string
}

func (s *FileCacheStore) cachePath(configID uint) string {
	return filepath.Join(s.CacheDir, "webdav_directory_cache_"+strconv.FormatUint(uint64(configID), 10)+".json")
}

func (s *FileCacheStore) Load(configID uint) (*[]TreeEntry, error) {
	data, err := os.ReadFile(s.cachePath(configID))
	if err != nil {
		return nil, err
	}
	var tree []TreeEntry
	if err := json.Unmarshal(data, &tree); err != nil {
		return nil, err
	}
	return &tree, nil
}

func (s *FileCacheStore) Save(configID uint, tree *[]TreeEntry) error {
	if err := os.MkdirAll(s.CacheDir, 0o777); err != nil {
		return err
	}
	data, err := json.MarshalIndent(tree, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(s.cachePath(configID), data, 0o777)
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

// Traverse 递归遍历远程目录并生成 .strm / 投递下载任务（原版 list_files_recursive_with_cache）
// onFile 回调：isVideo → 生成 strm；isDownload → 加入下载队列
type TraverseHooks struct {
	OnVideo     func(entry *Entry, localDir string, remoteDir string) error
	OnDownload  func(entry *Entry, localDir string) error
}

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
	if visited[directory] {
		return nil, nil
	}
	visited[directory] = true

	// 随机停顿区间（min>max 时兜底取 min）
	minInt, maxInt := cfg.MinInterval, cfg.MaxInterval
	if maxInt < minInt {
		maxInt = minInt
	}
	interval := 0
	if maxInt > 0 {
		interval = rand.Intn(maxInt-minInt+1) + minInt
	}

	decodedDir, _ := url.PathUnescape(directory)
	logf("info", "尝试遍历目录: %s", decodedDir)

	entries, err := client.List(ctx, directory)
	if err != nil {
		logf("error", "列出目录失败 %s: %v", decodedDir, err)
		return nil, nil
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
		select {
		case <-ctx.Done():
			return tree, ctx.Err()
		default:
		}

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
			children, _ := Traverse(ctx, client, f.Href, cfg, settings, localTree, stats, hooks, visited, logf)
			entry.Children = children
			time.Sleep(time.Duration(interval) * time.Second)
		} else {
			ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(f.Name), "."))
			time.Sleep(time.Duration(interval) * time.Second)

			if settings.VideoFormats[ext] {
				stats.VideoFound++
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
				stats.DownloadFound++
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
	return tree, nil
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
		stats.StrmExisting++
		return nil
	}

	// .strm 内容 = alist /d/ 下载链接（原版语义：href 去 /dav 前缀）
	link := client.DownloadURL(entry.Href)
	strmPath := filepath.Join(localDir, strmFileName)
	if err := os.WriteFile(strmPath, []byte(link), 0o777); err != nil {
		return err
	}
	_ = os.Chmod(strmPath, 0o777)
	stats.StrmCreated++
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
}
