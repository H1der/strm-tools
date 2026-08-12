package logger

import (
	"fmt"
	"sync"
	"time"

	"strm-tools/internal/models"

	"gorm.io/gorm"
)

// Service 运行日志：写 DB（logs 表），支持分页查询与保留期清理
type Service struct {
	db *gorm.DB
	mu sync.Mutex // 并发遍历下多 worker 写日志串行化（SQLite 单写者）
}

func New(db *gorm.DB) *Service {
	return &Service{db: db}
}

func (s *Service) Log(configID uint, taskID string, runID uint, level, format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	s.mu.Lock()
	s.db.Create(&models.Log{
		ConfigID:  configID,
		TaskID:    taskID,
		RunID:     runID,
		Level:     level,
		Message:   msg,
		CreatedAt: time.Now(),
	})
	s.mu.Unlock()
}

func (s *Service) Info(configID uint, taskID string, runID uint, format string, args ...any) {
	s.Log(configID, taskID, runID, "info", format, args...)
}

func (s *Service) Error(configID uint, taskID string, runID uint, format string, args ...any) {
	s.Log(configID, taskID, runID, "error", format, args...)
}

// Query 分页查询：游标式（id < before 倒序），page=1 取最新
func (s *Service) Query(configID *uint, taskID string, beforeID uint, pageSize int) ([]models.Log, error) {
	q := s.db.Order("id DESC").Limit(pageSize)
	if configID != nil {
		q = q.Where("config_id = ?", *configID)
	}
	if taskID != "" {
		q = q.Where("task_id = ?", taskID)
	}
	if beforeID > 0 {
		q = q.Where("id < ?", beforeID)
	}
	var logs []models.Log
	if err := q.Find(&logs).Error; err != nil {
		return nil, err
	}
	return logs, nil
}

// Cleanup 按保留天数清理旧日志
func (s *Service) Cleanup(retentionDays int) error {
	if retentionDays <= 0 {
		return nil
	}
	cutoff := time.Now().AddDate(0, 0, -retentionDays)
	return s.db.Where("created_at < ?", cutoff).Delete(&models.Log{}).Error
}
