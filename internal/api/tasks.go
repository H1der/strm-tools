package api

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"strm-tools/internal/models"
	"strm-tools/internal/services/scheduler"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type TaskHandler struct {
	db    *gorm.DB
	sched *scheduler.Service
}

func NewTaskHandler(db *gorm.DB, sched *scheduler.Service) *TaskHandler {
	return &TaskHandler{db: db, sched: sched}
}

func (h *TaskHandler) Register(r *gin.RouterGroup, auth gin.HandlerFunc) {
	g := r.Group("", auth)
	g.GET("/tasks", h.list)
	g.POST("/tasks", h.create)
	g.POST("/tasks/batch", h.batch)
	g.PUT("/tasks/:id", h.update)
	g.DELETE("/tasks/:id", h.delete)
	g.POST("/tasks/:id/run", h.runNow)
	g.GET("/task-runs", h.listRuns)
}

// taskDTO 任务出参：引擎名/URL 与校验目标任务名只读带出
type taskDTO struct {
	ID                  string     `json:"id"`
	Name                string     `json:"name"`
	EngineID            uint       `json:"engine_id"`
	EngineName          string     `json:"engine_name"`
	EngineURL           string     `json:"engine_url"`
	RootPath            string     `json:"root_path"`
	TargetDirectory     string     `json:"target_directory"`
	DownloadEnabled     bool       `json:"download_enabled"`
	DownloadMinInterval int        `json:"download_min_interval"`
	DownloadMaxInterval int        `json:"download_max_interval"`
	Concurrency         int        `json:"concurrency"`
	UpdateMode          string     `json:"update_mode"`
	SyncDelete          bool       `json:"sync_delete"` // strm_copy 模式：同步删除开关
	TaskMode            string     `json:"task_mode"`
	TargetTaskID        string     `json:"target_task_id"`
	TargetTaskName      string     `json:"target_task_name"`
	CronExpr            string     `json:"cron_expr"`
	IntervalType        string     `json:"interval_type"`
	IntervalValue       string     `json:"interval_value"`
	IntervalDesc        string     `json:"interval_desc"`
	Enabled             bool       `json:"enabled"`
	LastRunAt           *time.Time `json:"last_run_at"`
	NextRunAt           *time.Time `json:"next_run_at"`
}

func (h *TaskHandler) toTaskDTO(t *models.Task) taskDTO {
	d := taskDTO{
		ID:                  t.ID,
		Name:                t.Name,
		EngineID:            t.EngineID,
		RootPath:            t.RootPath,
		TargetDirectory:     t.TargetDirectory,
		DownloadEnabled:     t.DownloadEnabled,
		DownloadMinInterval: t.DownloadMinInterval,
		DownloadMaxInterval: t.DownloadMaxInterval,
		Concurrency:         t.Concurrency,
		UpdateMode:          t.UpdateMode,
		SyncDelete:          t.SyncDelete,
		TaskMode:            t.TaskMode,
		CronExpr:            t.CronExpr,
		IntervalType:        t.IntervalType,
		IntervalValue:       t.IntervalValue,
		IntervalDesc:        scheduler.DescribeInterval(t.IntervalType, t.IntervalValue),
		Enabled:             t.Enabled,
		LastRunAt:           t.LastRunAt,
		NextRunAt:           t.NextRunAt,
	}
	if t.EngineID > 0 {
		var e models.Engine
		if err := h.db.Select("name", "url").First(&e, t.EngineID).Error; err == nil {
			d.EngineName = e.Name
			d.EngineURL = e.URL
		}
	}
	if t.TargetTaskID != nil && *t.TargetTaskID != "" {
		d.TargetTaskID = *t.TargetTaskID
		var target models.Task
		if err := h.db.Select("name").First(&target, "id = ?", *t.TargetTaskID).Error; err == nil {
			d.TargetTaskName = target.Name
		}
	}
	return d
}

func (h *TaskHandler) list(c *gin.Context) {
	var tasks []models.Task
	if err := h.db.Order("created_at DESC").Find(&tasks).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "查询任务失败"})
		return
	}
	out := make([]taskDTO, 0, len(tasks))
	for i := range tasks {
		out = append(out, h.toTaskDTO(&tasks[i]))
	}
	c.JSON(http.StatusOK, out)
}

type taskReq struct {
	Name     string `json:"name" binding:"required"`
	TaskMode string `json:"task_mode" binding:"oneof=strm_creation strm_validation_quick strm_validation_slow strm_copy"`
	// strm_creation / strm_copy：引擎 + 路径 + 输出 + 并发 + 下载间隔
	EngineID            uint   `json:"engine_id"`
	RootPath            string `json:"root_path"`
	TargetDirectory     string `json:"target_directory"`
	DownloadEnabled     bool   `json:"download_enabled"`
	DownloadMinInterval int    `json:"download_min_interval"`
	DownloadMaxInterval int    `json:"download_max_interval"`
	Concurrency         int    `json:"concurrency"`
	UpdateMode          string `json:"update_mode"`
	SyncDelete          bool   `json:"sync_delete"` // strm_copy 模式：同步删除开关
	// strm_validation_*：校验目标（生成任务）
	TargetTaskID string `json:"target_task_id"`
	// 定时
	IntervalType  string `json:"interval_type" binding:"oneof=minute hourly daily weekly monthly custom"`
	IntervalValue string `json:"interval_value"`
	CronExpr      string `json:"cron_expr"` // custom 时提供
	Enabled       bool   `json:"enabled"`
}

// validateMode 按任务模式条件校验：
// 生成/复制模式 → 引擎存在 + 远程路径/输出目录必填；校验模式 → 校验目标必填且为 strm_creation 任务
func (h *TaskHandler) validateMode(req *taskReq) error {
	if strings.HasPrefix(req.TaskMode, "strm_validation") {
		if strings.TrimSpace(req.TargetTaskID) == "" {
			return errors.New("校验任务必须选择校验目标（生成任务）")
		}
		var target models.Task
		if err := h.db.First(&target, "id = ?", req.TargetTaskID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return errors.New("校验目标任务不存在，请刷新后重试")
			}
			return errors.New("查询校验目标任务失败")
		}
		if target.TaskMode != "strm_creation" {
			return errors.New("校验目标必须是 STRM 生成任务")
		}
		return nil
	}
	// strm_creation / strm_copy
	if req.EngineID == 0 {
		return errors.New("请选择引擎")
	}
	var eng models.Engine
	if err := h.db.First(&eng, req.EngineID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return errors.New("所选引擎不存在，请刷新后重试")
		}
		return errors.New("查询引擎失败")
	}
	if strings.TrimSpace(req.RootPath) == "" {
		return errors.New("请选择远程路径")
	}
	if strings.TrimSpace(req.TargetDirectory) == "" {
		return errors.New("请填写输出目录")
	}
	return nil
}

// applyModeFields 写入模式相关字段（生成/复制字段或校验目标），模式切换时清理另一侧字段
func (h *TaskHandler) applyModeFields(t *models.Task, req *taskReq) {
	if strings.HasPrefix(req.TaskMode, "strm_validation") {
		targetID := strings.TrimSpace(req.TargetTaskID)
		t.TargetTaskID = &targetID
		t.EngineID = 0
		t.RootPath = ""
		t.TargetDirectory = ""
		t.DownloadEnabled = false
		t.DownloadMinInterval = 0
		t.DownloadMaxInterval = 0
		t.Concurrency = 0
		t.UpdateMode = ""
		t.SyncDelete = false
		return
	}
	t.TargetTaskID = nil
	t.EngineID = req.EngineID
	t.RootPath = strings.TrimSpace(req.RootPath)
	t.TargetDirectory = strings.TrimSpace(req.TargetDirectory)
	t.Concurrency = req.Concurrency
	t.DownloadMinInterval = req.DownloadMinInterval
	t.DownloadMaxInterval = req.DownloadMaxInterval
	if req.TaskMode == "strm_copy" {
		// strm 复制：下载开关与更新模式不适用（D6），入库清空；同步删除开关保留
		t.DownloadEnabled = false
		t.UpdateMode = ""
		t.SyncDelete = req.SyncDelete
		return
	}
	// strm_creation
	t.DownloadEnabled = req.DownloadEnabled
	t.UpdateMode = req.UpdateMode
	t.SyncDelete = false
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
	if err := h.validateMode(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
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
		TaskMode:      req.TaskMode,
		CronExpr:      expr,
		IntervalType:  req.IntervalType,
		IntervalValue: req.IntervalValue,
		Enabled:       req.Enabled,
	}
	h.applyModeFields(&task, &req)
	if err := h.sched.Create(&task); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "创建任务失败"})
		return
	}
	c.JSON(http.StatusOK, h.toTaskDTO(&task))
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
	if err := h.validateMode(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	expr, err := buildCron(&req)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	task.Name = req.Name
	task.TaskMode = req.TaskMode
	task.CronExpr = expr
	task.IntervalType = req.IntervalType
	task.IntervalValue = req.IntervalValue
	task.Enabled = req.Enabled
	h.applyModeFields(&task, &req)
	if err := h.sched.Update(&task); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "更新任务失败"})
		return
	}
	c.JSON(http.StatusOK, h.toTaskDTO(&task))
}

// delete 删除任务：级联清理运行记录/日志/失效记录（按 task_id），任务生命周期独立
func (h *TaskHandler) delete(c *gin.Context) {
	id := c.Param("id")
	if err := h.sched.Delete(id); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "删除任务失败"})
		return
	}
	h.deleteCascade(id)
	c.JSON(http.StatusOK, gin.H{"message": "已删除"})
}

// deleteCascade 按 task_id 级联清理运行记录/日志/失效记录
func (h *TaskHandler) deleteCascade(id string) {
	h.db.Where("task_id = ?", id).Delete(&models.TaskRun{})
	h.db.Where("task_id = ?", id).Delete(&models.Log{})
	h.db.Where("task_id = ?", id).Delete(&models.InvalidTree{})
}

// batchReq 批量操作请求
type batchReq struct {
	IDs    []string `json:"ids"`
	Action string   `json:"action" binding:"oneof=enable disable delete"`
}

// batch 批量操作：enable/disable 逐条走 scheduler.Update（同步 cron 注册与 next_run_at，幂等）；
// delete 逐条 scheduler.Delete + 级联清理。空 ids → 400。
func (h *TaskHandler) batch(c *gin.Context) {
	var req batchReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "参数不完整或不合法"})
		return
	}
	if len(req.IDs) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请选择要操作的任务"})
		return
	}
	switch req.Action {
	case "enable", "disable":
		enabled := req.Action == "enable"
		for _, id := range req.IDs {
			var task models.Task
			if err := h.db.First(&task, "id = ?", id).Error; err != nil {
				continue // 已删除的任务跳过（幂等）
			}
			if task.Enabled == enabled {
				continue // 已是目标状态，无需重复注册（幂等）
			}
			task.Enabled = enabled
			if err := h.sched.Update(&task); err != nil {
				continue // 单条失败不阻塞其余任务
			}
		}
	case "delete":
		for _, id := range req.IDs {
			if err := h.sched.Delete(id); err != nil {
				continue
			}
			h.deleteCascade(id)
		}
	}
	c.JSON(http.StatusOK, gin.H{"count": len(req.IDs)})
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

// listRuns 最近任务运行记录（含任务名）
func (h *TaskHandler) listRuns(c *gin.Context) {
	var runs []models.TaskRun
	if err := h.db.Order("id DESC").Limit(100).Find(&runs).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "查询运行记录失败"})
		return
	}
	out := make([]gin.H, 0, len(runs))
	for _, r := range runs {
		row := gin.H{
			"id":          r.ID,
			"task_id":     r.TaskID,
			"started_at":  r.StartedAt,
			"finished_at": r.FinishedAt,
			"status":      r.Status,
			"error":       r.Error,
			"task_name":   "",
		}
		if r.TaskID != "" {
			var t models.Task
			if err := h.db.Select("name").First(&t, "id = ?", r.TaskID).Error; err == nil {
				row["task_name"] = t.Name
			}
		}
		out = append(out, row)
	}
	c.JSON(http.StatusOK, out)
}
