package strmcopy

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"strm-tools/internal/alist"
	"strm-tools/internal/config"
	"strm-tools/internal/models"
	"strm-tools/internal/services/download"
	"strm-tools/internal/services/logger"
	"strm-tools/internal/services/strm"
	"strm-tools/internal/util"

	"gorm.io/gorm"
)

// Service strm 复制：把 openlist/alist 上已生成的 .strm 文件复制到本地输出目录（保持目录结构），
// 增量同步（本地已存在且大小相等跳过），可选同步删除。与 runner/validator 同构：
// 独立服务 + 防重 map + TaskRun/日志，由调度器构造注入分发。
type Service struct {
	db      *gorm.DB
	cfg     *config.Config
	log     *logger.Service
	mu      sync.Mutex
	running map[string]bool // 同一任务防重
}

func New(db *gorm.DB, cfg *config.Config) *Service {
	return &Service{
		db:      db,
		cfg:     cfg,
		log:     logger.New(db),
		running: map[string]bool{},
	}
}

// copyStats 一次复制运行的统计（并发安全：遍历 worker + 下载队列多 goroutine 写入）
type copyStats struct {
	Found   atomic.Int64 // 远端找到的 .strm 数
	Copied  atomic.Int64 // 新建
	Skipped atomic.Int64 // 跳过（本地已存在且大小相等）
	Failed  atomic.Int64 // 单文件复制失败
	Deleted atomic.Int64 // 删除本地多余 .strm（SyncDelete 开启时）
}

// Run 同步执行一次复制任务。返回 runID（TaskRun 记录），用于日志关联。
func (s *Service) Run(taskID string) uint {
	s.mu.Lock()
	if s.running[taskID] {
		s.mu.Unlock()
		s.log.Info(0, taskID, 0, "任务 %s 正在运行中，跳过本次触发", taskID)
		s.log.Flush() // 该路径没有任务收尾的 Flush，需要立即落库才能被看到
		return 0
	}
	s.running[taskID] = true
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.running, taskID)
		s.mu.Unlock()
	}()

	// 任务运行记录
	run := models.TaskRun{
		TaskID:    taskID,
		Status:    "running",
		StartedAt: time.Now(),
	}
	if err := s.db.Create(&run).Error; err != nil {
		return 0
	}
	runID := run.ID
	// 日志走内存缓冲：任务结束时刷盘，保证本次运行的日志立即可见
	defer s.log.Flush()
	finish := func(status string, errMsg string) {
		now := time.Now()
		s.db.Model(&models.TaskRun{}).Where("id = ?", runID).Updates(map[string]any{
			"status":      status,
			"finished_at": now,
			"error":       errMsg,
		})
	}

	logf := func(level, format string, args ...any) {
		if level == "error" {
			s.log.Error(0, taskID, runID, format, args...)
		} else {
			s.log.Info(0, taskID, runID, format, args...)
		}
	}

	// 读取任务
	var task models.Task
	if err := s.db.First(&task, "id = ?", taskID).Error; err != nil {
		logf("error", "无法获取任务 %s 的任务，程序终止。", taskID)
		finish("failed", "任务不存在")
		return runID
	}

	// 读取引擎（地址+令牌在 engines 表，任务通过 engine_id 引用）
	var engine models.Engine
	if err := s.db.First(&engine, task.EngineID).Error; err != nil {
		logf("error", "任务「%s」未关联引擎，请编辑任务选择引擎", task.Name)
		finish("failed", "任务未关联引擎，请编辑任务选择引擎")
		return runID
	}
	token, err := util.Decrypt(s.cfg.SecretKey, engine.TokenEnc)
	if err != nil || token == "" {
		logf("error", "引擎「%s」缺少令牌或令牌无效，请编辑引擎重新填写（解密失败: %v）", engine.Name, err)
		finish("failed", fmt.Sprintf("引擎「%s」缺少令牌或令牌无效，请编辑引擎重新填写", engine.Name))
		return runID
	}

	settings, err := s.loadSettings()
	if err != nil {
		logf("error", "加载脚本配置失败: %v", err)
		finish("failed", "加载设置失败")
		return runID
	}

	logf("info", "正在执行任务「%s」，目标地址: %s", task.Name, engine.URL)

	ctx := context.Background()
	ac := alist.New(engine.URL, token)
	stats := &copyStats{}

	// 复制前强制刷新目录（alist HTTP API，带 token；失败仅记日志，不中断）
	if err := ac.RefreshDir(ctx, task.RootPath); err != nil {
		logf("error", "刷新目录失败: %v", err)
	} else {
		logf("info", "目录刷新成功: %s", task.RootPath)
	}

	// 根路径可达性硬校验：令牌无效/引擎不可达/路径不存在 → 整体 failed（单文件失败才不中断）
	if _, err := ac.List(ctx, task.RootPath); err != nil {
		logf("error", "列目录失败 %s: %v", task.RootPath, err)
		finish("failed", fmt.Sprintf("远程路径列表失败: %v", err))
		return runID
	}

	traverseCfg := &strm.ConfigForTraverse{
		RootPath:        task.RootPath,
		TargetDirectory: task.TargetDirectory,
		DownloadEnabled: false, // 复制模式 .strm 全量入队，不依赖下载开关
		MinInterval:     task.DownloadMinInterval,
		MaxInterval:     task.DownloadMaxInterval,
		Concurrency:     task.Concurrency,
	}

	// 下载队列（复用：匿名 GET /d/ 直链 + 随机间隔限速 + SizeEqSkip 增量跳过）
	queue := download.NewQueue(3, task.DownloadMinInterval, task.DownloadMaxInterval)
	defer queue.Close()
	queue.OnDone = func(downloaded bool, err error) {
		if err != nil {
			stats.Failed.Add(1)
			logf("error", "strm 复制下载失败: %v", err)
			return
		}
		if downloaded {
			stats.Copied.Add(1)
			logf("info", "strm 复制进度: %d/%d", stats.Copied.Load(), stats.Found.Load())
		} else {
			stats.Skipped.Add(1)
		}
	}

	// 远端 .strm 相对路径集合（删除 pass 比对用；OnStrm 被并发 worker 调用，需要互斥）
	var remoteMu sync.Mutex
	remoteSet := map[string]bool{}

	hooks := &strm.TraverseHooks{
		OnStrm: func(entry *strm.Entry, localDir string, remoteDir string) error {
			rel, err := filepath.Rel(task.TargetDirectory, filepath.Join(localDir, entry.Name))
			if err != nil {
				return err
			}
			remoteMu.Lock()
			remoteSet[filepath.ToSlash(rel)] = true
			remoteMu.Unlock()
			stats.Found.Add(1)
			// 增量键 = 本地存在且大小相等（taosync 普通模式同款语义）
			queue.Add(download.Task{
				URL:        ac.DownloadURL(entry.Href),
				LocalDir:   localDir,
				FileName:   entry.Name,
				Size:       entry.Size,
				SizeEqSkip: entry.Size,
			})
			return nil
		},
	}

	// 遍历远程目录树（worker 池并发 + Pacer 限速），.strm 走 OnStrm 入队
	if _, err := strm.Traverse(ctx, ac, task.RootPath, traverseCfg, settings,
		map[string]map[string]bool{}, &strm.RunnerStats{}, hooks, map[string]bool{}, logf); err != nil {
		logf("error", "遍历失败: %v", err)
	}

	queue.Close() // 等待全部下载完成

	// 同步删除 pass：本地不在远端集合的 .strm 删除 + 自底向上清理空目录
	if task.SyncDelete {
		stats.Deleted.Add(int64(s.deletePass(&task, remoteSet, logf)))
	}

	logf("info", "共找到 %d 个远程 .strm，新建 %d 个，跳过 %d 个，失败 %d 个",
		stats.Found.Load(), stats.Copied.Load(), stats.Skipped.Load(), stats.Failed.Load())
	if task.SyncDelete {
		logf("info", "删除本地多余 .strm %d 个", stats.Deleted.Load())
	}

	finish("success", "")
	return runID
}

// deletePass 删除本地 TargetDirectory 下远端集合外的 .strm 文件，并自底向上清理空目录。
// 只删扩展名为 .strm 的文件（大小写不敏感）、不碰其他类型文件；绝不删除 TargetDirectory 根本身。
// 返回删除的文件数。
func (s *Service) deletePass(task *models.Task, remoteSet map[string]bool, logf func(level, format string, args ...any)) int {
	root := filepath.Clean(task.TargetDirectory)
	var files []string
	var dirs []string
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil // 单条目错误跳过（目录不存在等）
		}
		if d.IsDir() {
			dirs = append(dirs, p)
			return nil
		}
		if strings.HasSuffix(strings.ToLower(d.Name()), ".strm") {
			files = append(files, p)
		}
		return nil
	})

	deleted := 0
	for _, f := range files {
		rel, err := filepath.Rel(root, f)
		if err != nil {
			continue
		}
		if remoteSet[filepath.ToSlash(rel)] {
			continue // 远端仍存在，保留
		}
		if err := os.Remove(f); err != nil {
			logf("error", "删除本地多余 .strm 失败: %s: %v", f, err)
			continue
		}
		deleted++
		logf("info", "删除本地多余 .strm: %s", f)
	}

	// 自底向上清理空目录（os.Remove 对非空目录报错即跳过，实现"只删空目录"）
	sort.Slice(dirs, func(i, j int) bool { return len(dirs[i]) > len(dirs[j]) })
	for _, d := range dirs {
		if filepath.Clean(d) == root {
			continue // 绝不删根本身
		}
		if err := os.Remove(d); err == nil {
			logf("info", "清理空目录: %s", d)
		}
	}
	return deleted
}

// loadSettings 读取脚本级设置（遍历分类复用同一结构）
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
