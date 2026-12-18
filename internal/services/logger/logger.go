package logger

import (
	"fmt"
	"log"
	"sync"
	"time"

	"strm-tools/internal/models"

	"gorm.io/gorm"
)

var cleanupBatchSize = 1000

// 日志写入批量参数：每条日志单独 INSERT 在 SQLite 上是 fsync 级别开销（实测 WAL 下 3.7ms/条），
// 遍历上万文件时把 worker 全堵在日志锁上。改为攒批写入 + 定时兜底刷新。
// 用 var 而非 const：测试需要调小批大小与刷新间隔。
var (
	logFlushSize     = 200                    // 攒够多少条立即刷盘
	logFlushInterval = 500 * time.Millisecond // 兜底刷新间隔（也即 UI 可见的日志延迟上限）
)

// 默认分页大小与上限（页码式分页）
const (
	defaultPageSize = 50
	maxPageSize     = 500
)

// Service 运行日志：写 DB（logs 表），支持分页查询与保留期清理。
// 写入走内存缓冲：攒够 logFlushSize 条或每 logFlushInterval 刷一次盘，
// 避免遍历上万文件时每条日志一次 fsync 把 worker 拖住。
type Service struct {
	db *gorm.DB

	flushMu   sync.Mutex // 仅一个批次写库，避免多个 worker 同时争用 SQLite 写锁
	mu        sync.Mutex
	buf       []models.Log // 待写日志缓冲（受 mu 保护）
	startOnce sync.Once
}

func New(db *gorm.DB) *Service {
	return &Service{db: db}
}

// Log 记录一条日志：先进缓冲，达到批大小则立即刷盘。
func (s *Service) Log(configID uint, taskID string, runID uint, level, format string, args ...any) {
	s.startOnce.Do(func() { go s.flushLoop(logFlushInterval) })

	entry := models.Log{
		ConfigID:  configID,
		TaskID:    taskID,
		RunID:     runID,
		Level:     level,
		Message:   fmt.Sprintf(format, args...),
		CreatedAt: time.Now(),
	}

	s.mu.Lock()
	s.buf = append(s.buf, entry)
	full := len(s.buf) >= logFlushSize
	s.mu.Unlock()

	if full {
		s.flush(true)
	}
}

// flushLoop 定时兜底刷盘：写入稀疏时也能让日志在 logFlushInterval 内落库。
func (s *Service) flushLoop(interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for range ticker.C {
		s.Flush()
	}
}

// Flush 把缓冲中的日志批量写入数据库（幂等，可在任务结束时主动调用）。
// 写入失败只打印到标准日志，不回填缓冲——避免故障时内存无限增长。
func (s *Service) Flush() {
	s.flush(false)
}

func (s *Service) flush(fullBatchOnly bool) {
	s.flushMu.Lock()
	defer s.flushMu.Unlock()

	s.mu.Lock()
	// 等待写锁期间，前一个调用可能已提交了该批日志。定时和收尾刷新仍写满所有余量。
	if len(s.buf) == 0 || (fullBatchOnly && len(s.buf) < logFlushSize) {
		s.mu.Unlock()
		return
	}
	rows := s.buf
	s.buf = make([]models.Log, 0, logFlushSize)
	s.mu.Unlock()

	if err := s.db.CreateInBatches(&rows, logFlushSize).Error; err != nil {
		log.Printf("写入运行日志失败（丢弃 %d 条）: %v", len(rows), err)
	}
}

func (s *Service) Info(configID uint, taskID string, runID uint, format string, args ...any) {
	s.Log(configID, taskID, runID, "info", format, args...)
}

func (s *Service) Error(configID uint, taskID string, runID uint, format string, args ...any) {
	s.Log(configID, taskID, runID, "error", format, args...)
}

// Query 游标式查询：id < before 倒序，beforeID=0 取最新一页（供增量加载用）
func (s *Service) Query(configID *uint, taskID string, beforeID uint, pageSize int) ([]models.Log, error) {
	q := s.query(configID, taskID)
	if beforeID > 0 {
		q = q.Where("id < ?", beforeID)
	}
	var logs []models.Log
	if err := q.Order("id DESC").Limit(pageSize).Find(&logs).Error; err != nil {
		return nil, err
	}
	return logs, nil
}

// Page 页码式分页：page 从 1 开始，返回该页数据与总条数（供翻页 UI 用）
func (s *Service) Page(configID *uint, taskID string, page, pageSize int) ([]models.Log, int64, error) {
	if page < 1 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = defaultPageSize
	}

	base := s.query(configID, taskID)
	var total int64
	if err := base.Session(&gorm.Session{}).Count(&total).Error; err != nil {
		return nil, 0, err
	}

	var logs []models.Log
	if err := base.Order("id DESC").Offset((page - 1) * pageSize).Limit(pageSize).Find(&logs).Error; err != nil {
		return nil, 0, err
	}
	return logs, total, nil
}

// query 组装筛选条件（不含排序与分页）
func (s *Service) query(configID *uint, taskID string) *gorm.DB {
	q := s.db.Model(&models.Log{})
	if configID != nil {
		q = q.Where("config_id = ?", *configID)
	}
	if taskID != "" {
		q = q.Where("task_id = ?", taskID)
	}
	return q
}

// Cleanup 按保留天数清理旧日志。分批删除，避免一次性删除长期持有 SQLite 写锁。
// 返回删除条数；retentionDays <= 0 视为不清理。
func (s *Service) Cleanup(retentionDays int) (int64, error) {
	if retentionDays <= 0 {
		return 0, nil
	}
	cutoff := time.Now().AddDate(0, 0, -retentionDays)
	var total int64
	for {
		s.mu.Lock()
		var ids []uint
		err := s.db.Model(&models.Log{}).
			Where("created_at < ?", cutoff).
			Order("id").Limit(cleanupBatchSize).Pluck("id", &ids).Error
		if err != nil {
			s.mu.Unlock()
			return total, err
		}
		if len(ids) == 0 {
			s.mu.Unlock()
			break
		}
		res := s.db.Where("id IN ?", ids).Delete(&models.Log{})
		s.mu.Unlock()
		if res.Error != nil {
			return total, res.Error
		}
		total += res.RowsAffected
		if len(ids) < cleanupBatchSize {
			break
		}
	}
	return total, nil
}

// RunRetention 启动时立即清理一次，之后每 24 小时清理一次（阻塞运行）。
// 必须先跑一次再等 tick：容器频繁重启时，只等 ticker 会永远等不到第一次清理。
func (s *Service) RunRetention(retentionDays int) {
	clean := func() {
		if retentionDays <= 0 {
			log.Printf("日志保留期为 %d，已关闭自动清理", retentionDays)
			return
		}
		n, err := s.Cleanup(retentionDays)
		if err != nil {
			log.Printf("日志清理失败（保留 %d 天）: %v", retentionDays, err)
			return
		}
		if n > 0 {
			log.Printf("日志清理完成：删除 %d 条（保留 %d 天）", n, retentionDays)
		}
	}
	clean()
	ticker := time.NewTicker(24 * time.Hour)
	defer ticker.Stop()
	for range ticker.C {
		clean()
	}
}
