package validator

import (
	"encoding/json"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"go-alist-strm/internal/models"
	"go-alist-strm/internal/services/logger"
	"go-alist-strm/internal/services/runner"
	"go-alist-strm/internal/services/strm"

	"gorm.io/gorm"
)

// Service STRM 校验：quick（对照缓存树）与 slow（逐个请求验证）
type Service struct {
	db       *gorm.DB
	log      *logger.Service
	run      *runner.Runner
	settings *strm.Settings
	cfgDir   string
}

func New(db *gorm.DB, run *runner.Runner, cfgDir string) *Service {
	return &Service{
		db:     db,
		log:    logger.New(db),
		run:    run,
		cfgDir: cfgDir,
	}
}

// Validate 执行校验；mode = quick | slow
// 返回 runID（TaskRun 记录）
func (s *Service) Validate(configID uint, taskID, mode string) uint {
	run := models.TaskRun{
		TaskID:    taskID,
		ConfigID:  configID,
		Status:    "running",
		StartedAt: time.Now(),
	}
	if err := s.db.Create(&run).Error; err != nil {
		return 0
	}
	runID := run.ID
	finish := func(status, msg string) {
		now := time.Now()
		s.db.Model(&models.TaskRun{}).Where("id = ?", runID).Updates(map[string]any{
			"status":      status,
			"finished_at": now,
			"error":       msg,
		})
	}

	var cfgModel models.Config
	if err := s.db.First(&cfgModel, configID).Error; err != nil {
		s.log.Error(configID, taskID, runID, "无法获取配置ID %d 的配置", configID)
		finish("failed", "配置不存在")
		return runID
	}

	settings, err := s.loadSettings()
	if err != nil {
		s.log.Error(configID, taskID, runID, "加载脚本配置失败: %v", err)
		finish("failed", "加载设置失败")
		return runID
	}
	s.settings = settings

	logf := func(level, format string, args ...any) {
		if level == "error" {
			s.log.Error(configID, taskID, runID, format, args...)
		} else {
			s.log.Info(configID, taskID, runID, format, args...)
		}
	}

	var invalid []string
	switch mode {
	case "slow":
		invalid = s.slowScan(&cfgModel, logf)
	default:
		invalid = s.quickScan(&cfgModel, logf)
	}

	s.saveInvalidTrees(configID, cfgModel.TargetDirectory, invalid)
	logf("info", "校验完成，共发现 %d 个无效的 .strm 文件", len(invalid))
	finish("success", "")
	return runID
}

// quickScan 快扫：对照缓存树，多余+缺失 = 无效
func (s *Service) quickScan(cfg *models.Config, logf func(level, format string, args ...any)) []string {
	strmFiles := s.listLocalStrm(cfg.TargetDirectory, logf)
	logf("info", "找到 %d 个本地 .strm 文件", len(strmFiles))

	cache := &strm.FileCacheStore{CacheDir: filepath.Join(s.cfgDir, "cache")}
	_ = cache

	// 缓存 24 小时有效，过期则重建（原版 fast_scan）
	if !s.cacheFresh(cfg.ID, logf) {
		logf("info", "缓存过期或不存在，正在重建缓存...")
		s.run.Run(cfg.ID, "")
	}

	tree, err := s.loadTree(cfg.ID)
	if err != nil || tree == nil {
		logf("warning", "未加载到缓存树，快扫将视为所有本地 .strm 文件无效。")
		return strmFiles
	}

	expected := s.buildExpectedSet(tree, cfg)
	localSet := map[string]bool{}
	for _, f := range strmFiles {
		localSet[f] = true
	}

	invalid := []string{}
	for f := range localSet {
		if !expected[f] {
			invalid = append(invalid, f)
		}
	}
	for f := range expected {
		if !localSet[f] {
			invalid = append(invalid, f)
		}
	}
	logf("info", "总共发现 %d 个无效的 .strm 文件（本地多余+缓存缺失）", len(invalid))
	return invalid
}

// slowScan 慢扫：逐个 HTTP 请求验证 .strm 链接
var httpErrRe = regexp.MustCompile(`\b\d{3}\s+\w+`)

func (s *Service) slowScan(cfg *models.Config, logf func(level, format string, args ...any)) []string {
	strmFiles := s.listLocalStrm(cfg.TargetDirectory, logf)
	invalid := []string{}
	minInt, maxInt := cfg.DownloadMinInterval, cfg.DownloadMaxInterval
	if minInt > maxInt {
		minInt, maxInt = maxInt, minInt
	}

	hc := &http.Client{Timeout: 30 * time.Second}
	for idx, f := range strmFiles {
		data, err := os.ReadFile(f)
		if err != nil {
			logf("error", "读取 .strm 文件失败: %v", err)
			invalid = append(invalid, f)
			continue
		}
		urlStr := strings.TrimSpace(string(data))
		if urlStr == "" {
			logf("warning", "空的 .strm 文件: %s", f)
			invalid = append(invalid, f)
			continue
		}

		logf("info", "(%d/%d) 正在验证: %s", idx+1, len(strmFiles), urlStr)
		req, err := http.NewRequest(http.MethodGet, urlStr, nil)
		if err != nil {
			logf("error", "链接解析失败: %v", err)
			invalid = append(invalid, f)
			continue
		}
		resp, err := hc.Do(req)
		if err != nil {
			logf("warning", "无效的 .strm 文件: %s，请求错误: %v", f, err)
			invalid = append(invalid, f)
			continue
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		resp.Body.Close()
		ct := resp.Header.Get("Content-Type")

		valid := false
		if resp.StatusCode == http.StatusOK {
			bodyStr := string(body)
			if !strings.HasPrefix(ct, "text/html") && !isTextish(body) {
				valid = true // 二进制内容 = 真实媒体流
			} else if strings.Contains(bodyStr, "<a href=") {
				valid = true
			} else if httpErrRe.MatchString(bodyStr) {
				// HTTP 错误文本（如 404 Not Found）
			} else {
				var j map[string]any
				if json.Unmarshal(body, &j) == nil {
					if _, hasCode := j["code"]; hasCode {
						// JSON code 字段 = alist 错误
						logf("warning", "无效的 .strm 文件: %s，返回 code: %v", f, j["code"])
						invalid = append(invalid, f)
						continue
					}
				}
				valid = true
			}
		} else {
			logf("warning", "无效的 .strm 文件: %s，HTTP %d", f, resp.StatusCode)
			invalid = append(invalid, f)
			continue
		}

		if valid {
			logf("info", "有效的 .strm 文件: %s", f)
		} else {
			logf("warning", "无效的 .strm 文件: %s", f)
			invalid = append(invalid, f)
		}

		// 随机间隔（防风控）
		interval := rand.Intn(maxInt-minInt+1) + minInt
		if maxInt < minInt {
			interval = minInt
		}
		time.Sleep(time.Duration(interval) * time.Second)
	}
	logf("info", "慢扫发现 %d 个无效的 .strm 文件", len(invalid))
	return invalid
}

// isTextish 粗略判断内容是否为文本（媒体流为二进制）
func isTextish(b []byte) bool {
	n := len(b)
	if n > 1024 {
		n = 1024
	}
	text := 0
	for _, c := range b[:n] {
		if c == 0 {
			return false // NUL 字节 → 二进制
		}
		if (c >= 32 && c < 127) || c == 9 || c == 10 || c == 13 || c >= 128 {
			text++
		}
	}
	return n > 0 && text*10 >= n*9
}

// listLocalStrm 遍历目标目录收集 .strm 文件
func (s *Service) listLocalStrm(targetDir string, logf func(level, format string, args ...any)) []string {
	var files []string
	_ = filepath.WalkDir(targetDir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if !d.IsDir() && strings.HasSuffix(strings.ToLower(d.Name()), ".strm") {
			files = append(files, filepath.Clean(p))
		}
		return nil
	})
	return files
}

// cacheFresh 缓存文件是否 24 小时内生成
func (s *Service) cacheFresh(configID uint, logf func(level, format string, args ...any)) bool {
	path := s.cachePath(configID)
	st, err := os.Stat(path)
	if err != nil {
		logf("warning", "缓存文件不存在: %s", path)
		return false
	}
	age := time.Since(st.ModTime())
	if age > 24*time.Hour {
		logf("info", "缓存文件已过期（%.2f小时），将重新生成缓存", age.Hours())
		return false
	}
	logf("info", "缓存文件存在且未过期（%.2f小时）", age.Hours())
	return true
}

// buildExpectedSet 从缓存树推导期望的 .strm 文件路径（原版 build_expected_strm_set）
func (s *Service) buildExpectedSet(tree *[]strm.TreeEntry, cfg *models.Config) map[string]bool {
	expected := map[string]bool{}
	threshold := int64(s.settings.SizeThresholdMB) * 1024 * 1024
	var walk func(entries []strm.TreeEntry)
	walk = func(entries []strm.TreeEntry) {
		for _, e := range entries {
			if e.IsDir {
				if len(e.Children) > 0 {
					walk(e.Children)
				}
				continue
			}
			if e.Size < threshold {
				continue
			}
			ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(e.Name), "."))
			if !s.settings.VideoFormats[ext] {
				continue
			}
			// 远程路径 → 本地路径映射
			rel := strings.TrimPrefix(e.Name, cfg.RootPath)
			rel = strings.TrimPrefix(rel, "/")
			localPath := filepath.Join(cfg.TargetDirectory, filepath.FromSlash(rel))
			strmName := strings.TrimSuffix(filepath.Base(localPath), filepath.Ext(localPath)) + ".strm"
			expected[filepath.Clean(filepath.Join(filepath.Dir(localPath), strmName))] = true
		}
	}
	walk(*tree)
	return expected
}

// loadTree 读取缓存树
func (s *Service) loadTree(configID uint) (*[]strm.TreeEntry, error) {
	data, err := os.ReadFile(s.cachePath(configID))
	if err != nil {
		return nil, err
	}
	var tree []strm.TreeEntry
	if err := json.Unmarshal(data, &tree); err != nil {
		return nil, err
	}
	return &tree, nil
}

// saveInvalidTrees 保存无效目录树（嵌套 JSON）到 DB，替换旧记录
func (s *Service) saveInvalidTrees(configID uint, targetDir string, invalidFiles []string) {
	tree := map[string]any{}
	for _, f := range invalidFiles {
		rel, err := filepath.Rel(targetDir, f)
		if err != nil {
			continue
		}
		parts := strings.Split(filepath.ToSlash(rel), "/")
		cur := tree
		for _, part := range parts[:len(parts)-1] {
			if part == "" {
				continue
			}
			next, ok := cur[part].(map[string]any)
			if !ok {
				next = map[string]any{}
				cur[part] = next
			}
			cur = next
		}
		cur[parts[len(parts)-1]] = "invalid"
	}
	data, _ := json.MarshalIndent(tree, "", "  ")

	// 删除旧记录，插入新记录
	s.db.Where("config_id = ?", configID).Delete(&models.InvalidTree{})
	s.db.Create(&models.InvalidTree{
		ConfigID:  configID,
		Directory: targetDir,
		Reason:    fmt.Sprintf("校验发现 %d 个无效 .strm 文件", len(invalidFiles)),
		TreeJSON:  string(data),
	})
}

func (s *Service) cachePath(configID uint) string {
	return filepath.Join(s.cfgDir, "cache", fmt.Sprintf("webdav_directory_cache_%d.json", configID))
}

// loadSettings 读取脚本设置
func (s *Service) loadSettings() (*strm.Settings, error) {
	var st models.Settings
	if err := s.db.First(&st).Error; err != nil {
		return nil, err
	}
	return &strm.Settings{
		VideoFormats:    splitSet(st.VideoFormats),
		SubtitleFormats: splitSet(st.SubtitleFormats),
		ImageFormats:    splitSet(st.ImageFormats),
		MetadataFormats: splitSet(st.MetadataFormats),
		SizeThresholdMB: st.SizeThresholdMB,
	}, nil
}

func splitSet(csv string) map[string]bool {
	m := map[string]bool{}
	for _, f := range strings.Split(csv, ",") {
		f = strings.TrimSpace(strings.ToLower(f))
		if f != "" {
			m[f] = true
		}
	}
	return m
}
