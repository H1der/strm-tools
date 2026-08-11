package api

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"go-alist-strm/internal/models"
	"go-alist-strm/internal/services/scheduler"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type TaskHandler struct {
	db  *gorm.DB
	sched *scheduler.Service
}

func NewTaskHandler(db *gorm.DB, sched *scheduler.Service) *TaskHandler {
	return &TaskHandler{db: db, sched: sched}
}

func (h *TaskHandler) Register(r *gin.RouterGroup, auth gin.HandlerFunc) {
	g := r.Group("", auth)
	g.GET("/tasks", h.list)
	g.POST("/tasks", h.create)
	g.PUT("/tasks/:id", h.update)
	g.DELETE("/tasks/:id", h.delete)
	g.POST("/tasks/:id/run", h.runNow)
	g.GET("/task-runs", h.listRuns)
}

type taskDTO struct {
	ID            string     `json:"id"`
	Name          string     `json:"name"`
	ConfigID      uint       `json:"config_id"`
	TaskMode      string     `json:"task_mode"`
	CronExpr      string     `json:"cron_expr"`
	IntervalType  string     `json:"interval_type"`
	IntervalValue string     `json:"interval_value"`
	IntervalDesc  string     `json:"interval_desc"`
	Enabled       bool       `json:"enabled"`
	LastRunAt     *time.Time `json:"last_run_at"`
	NextRunAt     *time.Time `json:"next_run_at"`
}

func toTaskDTO(t *models.Task) taskDTO {
	return taskDTO{
		ID:            t.ID,
		Name:          t.Name,
		ConfigID:      t.ConfigID,
		TaskMode:      t.TaskMode,
		CronExpr:      t.CronExpr,
		IntervalType:  t.IntervalType,
		IntervalValue: t.IntervalValue,
		IntervalDesc:  scheduler.DescribeInterval(t.IntervalType, t.IntervalValue),
		Enabled:       t.Enabled,
		LastRunAt:     t.LastRunAt,
		NextRunAt:     t.NextRunAt,
	}
}

func (h *TaskHandler) list(c *gin.Context) {
	var tasks []models.Task
	if err := h.db.Order("created_at DESC").Find(&tasks).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "查询任务失败"})
		return
	}
	out := make([]taskDTO, 0, len(tasks))
	for i := range tasks {
		out = append(out, toTaskDTO(&tasks[i]))
	}
	c.JSON(http.StatusOK, out)
}

type taskReq struct {
	Name          string `json:"name" binding:"required"`
	ConfigID      uint   `json:"config_id" binding:"required"`
	TaskMode      string `json:"task_mode" binding:"oneof=strm_creation strm_validation_quick strm_validation_slow"`
	IntervalType  string `json:"interval_type" binding:"oneof=minute hourly daily weekly monthly custom"`
	IntervalValue string `json:"interval_value"`
	CronExpr      string `json:"cron_expr"` // custom 时提供
	Enabled       bool   `json:"enabled"`
}

// buildCron 生成 cron 表达式：预设间隔转换；custom 直接使用（5 段自动补秒）
func buildCron(req *taskReq) (string, error) {
	if req.IntervalType == "custom" {
		expr := strings.TrimSpace(req.CronExpr)
		if expr == "" {
			return "", errors.New("自定义时间不能为空")
		}
		if strings.Count(expr, " ") == 4 {
			expr = "0 " + expr
		}
		return expr, nil
	}
	return scheduler.ConvertToCron(req.IntervalType, req.IntervalValue)
}

func (h *TaskHandler) create(c *gin.Context) {
	var req taskReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "参数不完整或不合法"})
		return
	}
	expr, err := buildCron(&req)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	task := models.Task{
		ID:            uuid.NewString(),
		Name:          req.Name,
		ConfigID:      req.ConfigID,
		TaskMode:      req.TaskMode,
		CronExpr:      expr,
		IntervalType:  req.IntervalType,
		IntervalValue: req.IntervalValue,
		Enabled:       req.Enabled,
	}
	if err := h.sched.Create(&task); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "创建任务失败"})
		return
	}
	c.JSON(http.StatusOK, toTaskDTO(&task))
}

func (h *TaskHandler) update(c *gin.Context) {
	id := c.Param("id")
	var req taskReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "参数不完整或不合法"})
		return
	}
	var task models.Task
	if err := h.db.First(&task, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "任务不存在"})
		return
	}
	expr, err := buildCron(&req)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	task.Name = req.Name
	task.ConfigID = req.ConfigID
	task.TaskMode = req.TaskMode
	task.CronExpr = expr
	task.IntervalType = req.IntervalType
	task.IntervalValue = req.IntervalValue
	task.Enabled = req.Enabled
	if err := h.sched.Update(&task); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "更新任务失败"})
		return
	}
	c.JSON(http.StatusOK, toTaskDTO(&task))
}

func (h *TaskHandler) delete(c *gin.Context) {
	id := c.Param("id")
	if err := h.sched.Delete(id); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "删除任务失败"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "已删除"})
}

func (h *TaskHandler) runNow(c *gin.Context) {
	id := c.Param("id")
	var task models.Task
	if err := h.db.First(&task, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "任务不存在"})
		return
	}
	h.sched.RunNow(&task)
	c.JSON(http.StatusOK, gin.H{"message": "任务已触发"})
}

// listRuns 最近任务运行记录（含任务名、配置名）
func (h *TaskHandler) listRuns(c *gin.Context) {
	var runs []models.TaskRun
	if err := h.db.Order("id DESC").Limit(100).Find(&runs).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "查询运行记录失败"})
		return
	}
	out := make([]gin.H, 0, len(runs))
	for _, r := range runs {
		row := gin.H{
			"id":         r.ID,
			"task_id":    r.TaskID,
			"config_id":  r.ConfigID,
			"started_at": r.StartedAt,
			"finished_at": r.FinishedAt,
			"status":     r.Status,
			"error":      r.Error,
			"task_name":  "",
			"config_name": "",
		}
		if r.TaskID != "" {
			var t models.Task
			if err := h.db.Select("name").First(&t, "id = ?", r.TaskID).Error; err == nil {
				row["task_name"] = t.Name
			}
		}
		var cfg models.Config
		if err := h.db.Select("name").First(&cfg, r.ConfigID).Error; err == nil {
			row["config_name"] = cfg.Name
		}
		out = append(out, row)
	}
	c.JSON(http.StatusOK, out)
}
