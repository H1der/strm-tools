package runner

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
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

// 单次运行的可取消上限与看门狗超时（2026-12-08 实盘教训）。
//
// 症状：某次运行卡在遍历中途（日志每 500ms 必刷盘，之后彻底静默），
// `running[taskID]` 永远不释放，此后每小时 cron 都记「正在运行中，跳过本次触发」，
// 任务永久停摆，只能靠重启容器解围。
//
// 两道保险：
//   - runCtx 带超时：遍历中的 ctx.Done() 分支能正常收尾；
//   - 看门狗：到点无论 goroutine 是否真退出，都强制把 run 置 failed 并删除 running 标记，
//     保证后续触发不被一次卡死永久挡掉（旧 goroutine 即使泄漏也不再阻塞调度）。
const defaultRunTimeout = 90 * time.Minute

// runTimeout 从环境变量 STRM_RUN_TIMEOUT_MINUTES 读取，非法/<=0 回退默认值。
func runTimeout() time.Duration {
	if v := strings.TrimSpace(os.Getenv("STRM_RUN_TIMEOUT_MINUTES")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			return time.Duration(n) * time.Minute
		}
	}
	return defaultRunTimeout
}

// Runner 执行一次任务的完整流程（原版 main.py process_with_cache）
type Runner struct {
	db      *gorm.DB
	cfg     *config.Config
	log     *logger.Service
	mu      sync.Mutex
	running map[string]bool // 同一任务防重
}

func New(db *gorm.DB, cfg *config.Config) *Runner {
	return &Runner{
		db:      db,
		cfg:     cfg,
		log:     logger.New(db),
		running: map[string]bool{},
	}
}

// Run 同步执行任务（生成 .strm）。返回 runID（TaskRun 记录），用于日志关联。
func (r *Runner) Run(taskID string) uint {
	r.mu.Lock()
	if r.running[taskID] {
		r.mu.Unlock()
		r.log.Info(0, taskID, 0, "任务 %s 正在运行中，跳过本次触发", taskID)
		r.log.Flush() // 该路径没有任务收尾的 Flush，需要立即落库才能被看到
		return 0
	}
	r.running[taskID] = true
	r.mu.Unlock()
	defer func() {
		r.mu.Lock()
		delete(r.running, taskID)
		r.mu.Unlock()
	}()

	// 任务运行记录
	run := models.TaskRun{
		TaskID:    taskID,
		Status:    "running",
		StartedAt: time.Now(),
	}
	if err := r.db.Create(&run).Error; err != nil {
		return 0
	}
	runID := run.ID
	// 日志走内存缓冲：任务结束时刷盘，保证本次运行的日志立即可见
	defer r.log.Flush()
	// finish 只允许生效一次：正常结束与看门狗都可能调用，后到者不得覆盖已定的终态
	var finished int32
	finish := func(status string, errMsg string) {
		if !atomic.CompareAndSwapInt32(&finished, 0, 1) {
			return
		}
		now := time.Now()
		r.db.Model(&models.TaskRun{}).Where("id = ?", runID).Updates(map[string]any{
			"status":      status,
			"finished_at": now,
			"error":       errMsg,
		})
	}

	// 看门狗：到点无论工作 goroutine 是否真的退出，都强制收尾并释放 running 标记。
	// 这是「一次卡死 = 永久停摆，只能重启容器」的解药：卡住的旧 goroutine 即使泄漏，
	// 也不会再挡住后续每小时触发。
	wd := time.AfterFunc(runTimeout(), func() {
		finish("failed", "运行超时（看门狗强制结束），已释放任务锁，后续触发可继续")
		r.mu.Lock()
		delete(r.running, taskID)
		r.mu.Unlock()
		r.log.Flush()
	})
	defer wd.Stop()

	logf := func(level, format string, args ...any) {
		if level == "error" {
			r.log.Error(0, taskID, runID, format, args...)
		} else {
			r.log.Info(0, taskID, runID, format, args...)
		}
	}

	// 读取任务
	var task models.Task
	if err := r.db.First(&task, "id = ?", taskID).Error; err != nil {
		logf("error", "无法获取任务 %s 的任务，程序终止。", taskID)
		finish("failed", "任务不存在")
		return runID
	}

	// 读取引擎（地址+令牌在 engines 表，任务通过 engine_id 引用）
	var engine models.Engine
	if err := r.db.First(&engine, task.EngineID).Error; err != nil {
		logf("error", "任务「%s」未关联引擎，请编辑任务选择引擎", task.Name)
		finish("failed", "任务未关联引擎，请编辑任务选择引擎")
		return runID
	}
	token, err := util.Decrypt(r.cfg.SecretKey, engine.TokenEnc)
	if err != nil || token == "" {
		logf("error", "引擎「%s」缺少令牌或令牌无效，请编辑引擎重新填写（解密失败: %v）", engine.Name, err)
		finish("failed", fmt.Sprintf("引擎「%s」缺少令牌或令牌无效，请编辑引擎重新填写", engine.Name))
		return runID
	}

	// 脚本级设置
	settings, err := r.loadSettings()
	if err != nil {
		logf("error", "加载脚本配置失败: %v", err)
		finish("failed", "加载设置失败")
		return runID
	}

	logf("info", "正在执行任务「%s」，目标地址: %s", task.Name, engine.URL)

	// 带超时的 ctx：看门狗到点时遍历里的 ctx.Done() 分支能正常收尾，
	// 而不是让 worker 永远等在 jobs 通道上（旧实现用 Background，永不取消）。
	ctx, cancel := context.WithTimeout(context.Background(), runTimeout())
	defer cancel()
	ac := alist.New(engine.URL, token)
	stats := &strm.RunnerStats{}

	// 增量更新前强制刷新目录（alist HTTP API，带 token）
	if err := ac.RefreshDir(ctx, task.RootPath); err != nil {
		logf("error", "刷新目录失败: %v", err)
	} else {
		logf("info", "目录刷新成功: %s", task.RootPath)
	}

	// 缓存存取：REDIS_ADDR 非空走 Redis，否则文件缓存（同 JSON 结构可互读）
	var cache strm.CacheStore
	if r.cfg.RedisAddr != "" {
		redisCache := strm.NewRedisCacheStore(r.cfg.RedisAddr, r.cfg.RedisPassword)
		defer redisCache.Close()
		cache = redisCache
	} else {
		cache = &strm.FileCacheStore{CacheDir: filepath.Join(r.cfg.ConfigDir, "cache")}
	}

	traverseCfg := &strm.ConfigForTraverse{
		RootPath:        task.RootPath,
		TargetDirectory: task.TargetDirectory,
		DownloadEnabled: task.DownloadEnabled,
		MinInterval:     task.DownloadMinInterval,
		MaxInterval:     task.DownloadMaxInterval,
		Concurrency:     task.Concurrency,
	}

	hooks := &strm.TraverseHooks{
		OnVideo: func(entry *strm.Entry, localDir string, existing map[string]bool) error {
			return strm.CreateStrm(ac, entry, settings, localDir, existing, stats, logf)
		},
	}
	var queue *download.Queue
	if task.DownloadEnabled {
		queue = download.NewQueue(3, task.DownloadMinInterval, task.DownloadMaxInterval)
		defer queue.Close()
		queue.OnDone = func(downloaded bool, err error) {
			if err != nil {
				logf("error", "下载失败: %v", err)
				return
			}
			if downloaded {
				stats.Downloaded.Add(1)
				logf("info", "文件下载进度: %d/%d", stats.Downloaded.Load(), stats.DownloadFound.Load())
			}
		}

		hooks.OnDownload = func(entry *strm.Entry, localDir string) error {
			queue.Add(download.Task{
				URL:      ac.DownloadURL(entry.Href),
				LocalDir: localDir,
				FileName: entry.Name,
				Size:     entry.Size,
			})
			return nil
		}
	}

	var cached *[]strm.TreeEntry
	if task.UpdateMode == "incremental" {
		logf("info", "正在执行增量更新...")
		cached, err = cache.Load(task.ID)
		if err == nil && cached != nil {
			traverseCfg.ReuseUnchanged = true
			traverseCfg.PrevTree = cached
		} else {
			logf("info", "没有找到缓存的目录树，执行全量更新。")
		}
	} else {
		logf("info", "正在执行全量更新...")
	}
	tree, err := strm.Traverse(ctx, ac, task.RootPath, traverseCfg, settings, stats, hooks, map[string]bool{}, logf)
	if err != nil {
		logf("error", "遍历失败: %v", err)
		finish("failed", err.Error())
		return runID
	}
	if stats.ListFailed.Load() {
		logf("error", "部分目录读取失败，跳过保存本轮缓存。")
	} else if strm.CompareTrees(cached, &tree) {
		logf("info", "本地目录树与云端一致，跳过更新。")
		if !task.DownloadEnabled {
			logf("info", "下载功能已禁用，程序即将退出。")
			finish("success", "")
			return runID
		}
	} else {
		if cached != nil {
			logf("info", "目录树发生变化，进行增量更新。")
		}
		if err := cache.Save(task.ID, &tree); err != nil {
			logf("error", "保存目录树缓存失败: %v", err)
		}
	}

	logf("info", "总共创建了 %d 个 .strm 文件", stats.StrmCreated.Load())
	if n := stats.StrmExisting.Load(); n > 0 {
		logf("info", "%d 个 .strm 文件已存在，未重复生成（未逐条记录）", n)
	}
	logf("info", "总共发现了 %d 个视频文件", stats.VideoFound.Load())
	if n := stats.DirReused.Load(); n > 0 {
		logf("info", "%d 个目录未变化，直接复用上次缓存（未发请求）", n)
	}
	if task.DownloadEnabled {
		logf("info", "总共需要下载 %d 个文件", stats.DownloadFound.Load())
		queue.Close() // 等待全部下载完成
		logf("info", "总共下载了 %d 个文件", stats.Downloaded.Load())
	} else {
		logf("info", "下载功能已禁用，跳过所有下载任务。")
	}

	finish("success", "")
	return runID
}

// loadSettings 读取脚本级设置（视频/字幕/图片/元数据格式 + 大小阈值）
func (r *Runner) loadSettings() (*strm.Settings, error) {
	var s models.Settings
	if err := r.db.First(&s).Error; err != nil {
		return nil, err
	}
	return &strm.Settings{
		VideoFormats:    splitSet(s.VideoFormats),
		SubtitleFormats: splitSet(s.SubtitleFormats),
		ImageFormats:    splitSet(s.ImageFormats),
		MetadataFormats: splitSet(s.MetadataFormats),
		SizeThresholdMB: s.SizeThresholdMB,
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
