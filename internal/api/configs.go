package api

import (
	"errors"
	"net/http"
	"strconv"

	"strm-tools/internal/config"
	"strm-tools/internal/models"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type ConfigHandler struct {
	db       *gorm.DB
	run      func(uint) // 触发一次配置运行（M5 注入真实 worker）
	onDelete func(uint) // 配置删除时的清理钩子（注销定时任务）
	cfg      *config.Config
}

func NewConfigHandler(db *gorm.DB, cfg *config.Config) *ConfigHandler {
	return &ConfigHandler{db: db, cfg: cfg, run: func(uint) {}, onDelete: func(uint) {}}
}

// SetRunner 注入运行器（M5 由 runner 服务调用）
func (h *ConfigHandler) SetRunner(run func(uint)) { h.run = run }

// SetOnDelete 注入配置删除清理钩子（注销相关定时任务）
func (h *ConfigHandler) SetOnDelete(fn func(uint)) { h.onDelete = fn }

func (h *ConfigHandler) Register(r *gin.RouterGroup, auth gin.HandlerFunc) {
	g := r.Group("", auth)
	g.GET("/configs", h.list)
	g.POST("/configs", h.create)
	g.GET("/configs/:id", h.get)
	g.PUT("/configs/:id", h.update)
	g.DELETE("/configs/:id", h.delete)
	g.POST("/configs/:id/copy", h.copy)
	g.POST("/configs/run", h.runBatch)
}

// configDTO 引擎信息只读（EngineName/EngineURL 来自 engines 表）
type configDTO struct {
	ID                  uint   `json:"id"`
	Name                string `json:"name"`
	EngineID            uint   `json:"engine_id"`
	EngineName          string `json:"engine_name"`
	EngineURL           string `json:"engine_url"`
	RootPath            string `json:"root_path"`
	TargetDirectory     string `json:"target_directory"`
	DownloadEnabled     bool   `json:"download_enabled"`
	DownloadMinInterval int    `json:"download_min_interval"`
	DownloadMaxInterval int    `json:"download_max_interval"`
	UpdateMode          string `json:"update_mode"`
}

func toDTO(m *models.Config, eng *models.Engine) configDTO {
	d := configDTO{
		ID:                  m.ID,
		Name:                m.Name,
		EngineID:            m.EngineID,
		RootPath:            m.RootPath,
		TargetDirectory:     m.TargetDirectory,
		DownloadEnabled:     m.DownloadEnabled,
		DownloadMinInterval: m.DownloadMinInterval,
		DownloadMaxInterval: m.DownloadMaxInterval,
		UpdateMode:          m.UpdateMode,
	}
	if eng != nil {
		d.EngineName = eng.Name
		d.EngineURL = eng.URL
	}
	return d
}

// loadEngineMap 加载全部引擎供 list 一次性 join（避免 N+1 查询）
func (h *ConfigHandler) loadEngineMap() (map[uint]*models.Engine, error) {
	var engines []models.Engine
	if err := h.db.Find(&engines).Error; err != nil {
		return nil, err
	}
	m := make(map[uint]*models.Engine, len(engines))
	for i := range engines {
		m[engines[i].ID] = &engines[i]
	}
	return m, nil
}

func (h *ConfigHandler) list(c *gin.Context) {
	var configs []models.Config
	if err := h.db.Order("id ASC").Find(&configs).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "查询配置失败"})
		return
	}
	engineMap, err := h.loadEngineMap()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "查询引擎失败"})
		return
	}
	out := make([]configDTO, 0, len(configs))
	for i := range configs {
		out = append(out, toDTO(&configs[i], engineMap[configs[i].EngineID]))
	}
	c.JSON(http.StatusOK, out)
}

func (h *ConfigHandler) get(c *gin.Context) {
	id := parseID(c)
	var m models.Config
	if err := h.db.First(&m, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": "配置不存在"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "查询失败"})
		return
	}
	var eng *models.Engine
	if m.EngineID > 0 {
		var e models.Engine
		if err := h.db.First(&e, m.EngineID).Error; err == nil {
			eng = &e
		}
	}
	c.JSON(http.StatusOK, toDTO(&m, eng))
}

type configReq struct {
	Name                string `json:"name" binding:"required"`
	EngineID            uint   `json:"engine_id" binding:"required"`
	RootPath            string `json:"root_path" binding:"required"`
	TargetDirectory     string `json:"target_directory" binding:"required"`
	DownloadEnabled     bool   `json:"download_enabled"`
	DownloadMinInterval int    `json:"download_min_interval"`
	DownloadMaxInterval int    `json:"download_max_interval"`
	UpdateMode          string `json:"update_mode" binding:"oneof=incremental full"`
}

// applyCommon 将请求写入模型（引擎在 create/update 中单独校验存在性）
func (h *ConfigHandler) applyCommon(m *models.Config, req *configReq) {
	m.Name = req.Name
	m.EngineID = req.EngineID
	m.RootPath = req.RootPath
	m.TargetDirectory = req.TargetDirectory
	m.DownloadEnabled = req.DownloadEnabled
	m.DownloadMinInterval = req.DownloadMinInterval
	m.DownloadMaxInterval = req.DownloadMaxInterval
	m.UpdateMode = req.UpdateMode
}

func (h *ConfigHandler) create(c *gin.Context) {
	var req configReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "参数不完整或不合法"})
		return
	}
	// 校验引擎存在（引擎创建时已验证过令牌，此处不触发网络请求）
	var eng models.Engine
	if err := h.db.First(&eng, req.EngineID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "所选引擎不存在，请刷新后重试"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "查询引擎失败"})
		return
	}
	var m models.Config
	h.applyCommon(&m, &req)
	if err := h.db.Create(&m).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "创建配置失败"})
		return
	}
	c.JSON(http.StatusOK, toDTO(&m, &eng))
}

func (h *ConfigHandler) update(c *gin.Context) {
	id := parseID(c)
	var req configReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "参数不完整或不合法"})
		return
	}
	var m models.Config
	if err := h.db.First(&m, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": "配置不存在"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "查询失败"})
		return
	}
	// 校验引擎存在（引擎创建时已验证过令牌，此处不触发网络请求）
	var eng models.Engine
	if err := h.db.First(&eng, req.EngineID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "所选引擎不存在，请刷新后重试"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "查询引擎失败"})
		return
	}
	h.applyCommon(&m, &req)
	if err := h.db.Save(&m).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "更新配置失败"})
		return
	}
	c.JSON(http.StatusOK, toDTO(&m, &eng))
}

func (h *ConfigHandler) delete(c *gin.Context) {
	id := parseID(c)
	if err := h.db.Delete(&models.Config{}, id).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "删除配置失败"})
		return
	}
	// 级联清理：注销并删除相关定时任务、失效记录
	h.onDelete(id)
	h.db.Where("config_id = ?", id).Delete(&models.InvalidTree{})
	c.JSON(http.StatusOK, gin.H{"message": "已删除"})
}

func (h *ConfigHandler) copy(c *gin.Context) {
	id := parseID(c)
	var src models.Config
	if err := h.db.First(&src, id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "配置不存在"})
		return
	}
	// 引擎信息只读带出（engine_id 原样复制，与源配置共享引擎）
	var eng *models.Engine
	if src.EngineID > 0 {
		var e models.Engine
		if err := h.db.First(&e, src.EngineID).Error; err == nil {
			eng = &e
		}
	}
	src.ID = 0
	src.Name = src.Name + " - 副本"
	if err := h.db.Create(&src).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "复制失败"})
		return
	}
	c.JSON(http.StatusOK, toDTO(&src, eng))
}

type runReq struct {
	IDs []uint `json:"ids" binding:"required,min=1"`
}

func (h *ConfigHandler) runBatch(c *gin.Context) {
	var req runReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "参数错误"})
		return
	}
	for _, id := range req.IDs {
		h.run(id)
	}
	c.JSON(http.StatusOK, gin.H{"message": "已提交运行", "count": len(req.IDs)})
}

func parseID(c *gin.Context) uint {
	id, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	return uint(id)
}
