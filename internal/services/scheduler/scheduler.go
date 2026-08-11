package scheduler

import (
	"fmt"
	"time"

	"go-alist-strm/internal/models"
	"go-alist-strm/internal/services/runner"
	"go-alist-strm/internal/services/validator"

	"github.com/robfig/cron/v3"
	"gorm.io/gorm"
)

// Service 内置调度器：任务存 DB，启动时注册，增删改实时同步
type Service struct {
	db   *gorm.DB
	cron *cron.Cron
	run  *runner.Runner
	val  *validator.Service
	ids  map[string]cron.EntryID // taskID -> cron entry id
	next map[string]time.Time    // taskID -> 下次执行时间
}

func New(db *gorm.DB, run *runner.Runner, val *validator.Service, tz string) *Service {
	loc, err := time.LoadLocation(tz)
	if err != nil {
		loc = time.Local
	}
	s := &Service{
		db:   db,
		cron: cron.New(cron.WithLocation(loc), cron.WithSeconds()),
		run:  run,
		val:  val,
		ids:  map[string]cron.EntryID{},
		next: map[string]time.Time{},
	}
	s.cron.Start()
	return s
}

// LoadAll 启动时注册所有启用任务（重启不丢，对应 PRD A4）
func (s *Service) LoadAll() error {
	var tasks []models.Task
	if err := s.db.Where("enabled = ?", true).Find(&tasks).Error; err != nil {
		return err
	}
	for i := range tasks {
		s.register(&tasks[i])
		s.refreshNextRun(&tasks[i])
	}
	return nil
}

// Create 新建任务并注册
func (s *Service) Create(t *models.Task) error {
	if err := s.db.Create(t).Error; err != nil {
		return err
	}
	s.register(t)
	s.refreshNextRun(t)
	return nil
}

// Update 更新任务并重新注册
func (s *Service) Update(t *models.Task) error {
	if err := s.db.Save(t).Error; err != nil {
		return err
	}
	s.unregister(t.ID)
	if t.Enabled {
		s.register(t)
	}
	s.refreshNextRun(t)
	return nil
}

// Delete 删除任务并注销
func (s *Service) Delete(taskID string) error {
	s.unregister(taskID)
	return s.db.Delete(&models.Task{}, "id = ?", taskID).Error
}

// DeleteByConfig 删除某配置下的全部任务并注销（配置删除时调用）
func (s *Service) DeleteByConfig(configID uint) error {
	var tasks []models.Task
	if err := s.db.Where("config_id = ?", configID).Find(&tasks).Error; err != nil {
		return err
	}
	for i := range tasks {
		s.unregister(tasks[i].ID)
	}
	return s.db.Where("config_id = ?", configID).Delete(&models.Task{}).Error
}

// RunNow 立即执行（原版 run_task_immediately）
func (s *Service) RunNow(t *models.Task) {
	go func() {
		runID := s.dispatch(t)
		if runID == 0 {
			return
		}
		// 更新 last_run
		now := time.Now()
		s.db.Model(t).Update("last_run_at", now)
	}()
}

// dispatch 按任务模式分发执行
func (s *Service) dispatch(t *models.Task) uint {
	switch t.TaskMode {
	case "strm_validation_quick":
		return s.val.Validate(t.ConfigID, t.ID, "quick")
	case "strm_validation_slow":
		return s.val.Validate(t.ConfigID, t.ID, "slow")
	default:
		return s.run.Run(t.ConfigID, t.ID)
	}
}

// register 注册 cron 条目；entry wrapper 负责更新 last_run/next_run
func (s *Service) register(t *models.Task) {
	if t.CronExpr == "" {
		return
	}
	expr := t.CronExpr
	var id cron.EntryID
	var err error
	id, err = s.cron.AddFunc(expr, func() {
		runID := s.dispatch(t)
		if runID == 0 {
			return
		}
		now := time.Now()
		s.db.Model(&models.Task{}).Where("id = ?", t.ID).Updates(map[string]any{
			"last_run_at": now,
			"next_run_at": s.cron.Entry(id).Next, // 滚动更新下次执行时间
		})
	})
	if err != nil {
		// cron 表达式非法：停用任务并记录
		s.db.Model(&models.Task{}).Where("id = ?", t.ID).Updates(map[string]any{
			"enabled": false,
		})
		return
	}
	s.ids[t.ID] = id
	s.next[t.ID] = s.cron.Entry(id).Next
}

func (s *Service) unregister(taskID string) {
	if id, ok := s.ids[taskID]; ok {
		s.cron.Remove(id)
		delete(s.ids, taskID)
	}
	delete(s.next, taskID)
}

// refreshNextRun 计算下一次执行时间并落库
func (s *Service) refreshNextRun(t *models.Task) {
	if !t.Enabled {
		s.db.Model(t).Update("next_run_at", nil)
		return
	}
	if next, ok := s.next[t.ID]; ok {
		s.db.Model(t).Update("next_run_at", next)
	}
}

// ConvertToCron 复刻原版 convert_to_cron_time（分钟/小时/天/周/月 → cron 表达式）
func ConvertToCron(intervalType, intervalValue string) (string, error) {
	var v int
	if _, err := fmt.Sscanf(intervalValue, "%d", &v); err != nil {
		return "", fmt.Errorf("间隔值必须为数字")
	}
	switch intervalType {
	case "minute":
		if v < 1 || v > 59 {
			return "", fmt.Errorf("分钟间隔值必须在 1 到 59 之间")
		}
		return fmt.Sprintf("0 */%d * * * *", v), nil
	case "hourly":
		if v < 1 || v > 23 {
			return "", fmt.Errorf("小时间隔值必须在 1 到 23 之间")
		}
		return fmt.Sprintf("0 0 */%d * * *", v), nil
	case "daily":
		if v < 1 || v > 31 {
			return "", fmt.Errorf("天数间隔值必须在 1 到 31 之间")
		}
		return fmt.Sprintf("0 0 0 */%d * *", v), nil
	case "weekly":
		if v < 0 || v > 6 {
			return "", fmt.Errorf("星期值必须在 0（周日）到 6（周六）之间")
		}
		return fmt.Sprintf("0 0 0 * * %d", v), nil
	case "monthly":
		if v < 1 || v > 12 {
			return "", fmt.Errorf("月份间隔值必须在 1 到 12 之间")
		}
		return fmt.Sprintf("0 0 0 1 */%d *", v), nil
	default:
		return "", fmt.Errorf("不支持的间隔类型")
	}
}

// DescribeInterval 复刻原版 parse_cron_time 的中文描述
func DescribeInterval(intervalType, intervalValue string) string {
	switch intervalType {
	case "minute":
		return fmt.Sprintf("每 %s 分钟", intervalValue)
	case "hourly":
		return fmt.Sprintf("每 %s 小时", intervalValue)
	case "daily":
		return fmt.Sprintf("每 %s 天", intervalValue)
	case "weekly":
		names := map[string]string{"0": "星期日", "1": "星期一", "2": "星期二", "3": "星期三", "4": "星期四", "5": "星期五", "6": "星期六"}
		return "每周的 " + names[intervalValue]
	case "monthly":
		return fmt.Sprintf("每 %s 个月", intervalValue)
	default:
		return "自定义时间"
	}
}
