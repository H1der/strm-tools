package api

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"strm-tools/internal/alist"
	"strm-tools/internal/config"
	"strm-tools/internal/models"
	"strm-tools/internal/util"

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

type configDTO struct {
	ID                  uint   `json:"id"`
	Name                string `json:"name"`
	URL                 string `json:"url"`
	Username            string `json:"username"`
	Token               string `json:"token,omitempty"` // 仅写入，永不返回明文
	RootPath            string `json:"root_path"`
	TargetDirectory     string `json:"target_directory"`
	DownloadEnabled     bool   `json:"download_enabled"`
	DownloadMinInterval int    `json:"download_min_interval"`
	DownloadMaxInterval int    `json:"download_max_interval"`
	UpdateMode          string `json:"update_mode"`
}

func toDTO(m *models.Config) configDTO {
	return configDTO{
		ID:                  m.ID,
		Name:                m.Name,
		URL:                 m.URL,
		Username:            m.Username,
		RootPath:            m.RootPath,
		TargetDirectory:     m.TargetDirectory,
		DownloadEnabled:     m.DownloadEnabled,
		DownloadMinInterval: m.DownloadMinInterval,
		DownloadMaxInterval: m.DownloadMaxInterval,
		UpdateMode:          m.UpdateMode,
	}
}

func (h *ConfigHandler) list(c *gin.Context) {
	var configs []models.Config
	if err := h.db.Order("id ASC").Find(&configs).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "查询配置失败"})
		return
	}
	out := make([]configDTO, 0, len(configs))
	for i := range configs {
		out = append(out, toDTO(&configs[i]))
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
	c.JSON(http.StatusOK, toDTO(&m))
}

type configReq struct {
	Name                string `json:"name" binding:"required"`
	URL                 string `json:"url" binding:"required"`
	Token               string `json:"token"`
	RootPath            string `json:"root_path" binding:"required"`
	TargetDirectory     string `json:"target_directory" binding:"required"`
	DownloadEnabled     bool   `json:"download_enabled"`
	DownloadMinInterval int    `json:"download_min_interval"`
	DownloadMaxInterval int    `json:"download_max_interval"`
	UpdateMode          string `json:"update_mode" binding:"oneof=incremental full"`
}

// normalizeURL 统一 alist 地址：去尾部 /，无 http(s) 前缀时补 http://
func normalizeURL(u string) string {
	u = strings.TrimRight(strings.TrimSpace(u), "/")
	if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
		u = "http://" + u
	}
	return u
}

// validateToken 用令牌验证 AList 连接（GET /api/me），成功返回用户名
func validateToken(ctx context.Context, url, token string) (string, error) {
	return alist.New(url, token).Validate(ctx)
}

// applyCommon 将请求写入模型（不含令牌，令牌在 create/update 中单独处理）
func (h *ConfigHandler) applyCommon(m *models.Config, req *configReq) {
	m.Name = req.Name
	m.URL = req.URL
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
	token := strings.TrimSpace(req.Token)
	if token == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "令牌不能为空，请从 AList 管理 - 设置 - 其他 中复制"})
		return
	}
	req.URL = normalizeURL(req.URL)

	// 验证令牌有效才保存，Username 存 /api/me 返回的用户名
	username, err := validateToken(c.Request.Context(), req.URL, token)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "令牌验证失败: " + err.Error()})
		return
	}
	tokenEnc, err := util.Encrypt(h.cfg.SecretKey, token)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "令牌加密失败"})
		return
	}
	var m models.Config
	h.applyCommon(&m, &req)
	m.TokenEnc = tokenEnc
	m.Username = username
	if err := h.db.Create(&m).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "创建配置失败"})
		return
	}
	c.JSON(http.StatusOK, toDTO(&m))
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
		c.JSON(http.StatusNotFound, gin.H{"error": "配置不存在"})
		return
	}
	req.URL = normalizeURL(req.URL)
	token := strings.TrimSpace(req.Token)

	// 编辑保护：修改地址时必须提供新令牌（防通过改地址窃取令牌）
	// 旧配置的 URL 可能未规范化（带尾 / 或缺 http://），对库中旧值同样规范化后再比较，避免误判为地址变更
	if req.URL != normalizeURL(m.URL) && token == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "修改地址必须提供新令牌"})
		return
	}
	h.applyCommon(&m, &req)

	// 令牌非空 → 验证通过后覆盖；令牌为空且地址未变 → 保留原令牌与用户名
	if token != "" {
		username, err := validateToken(c.Request.Context(), req.URL, token)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "令牌验证失败: " + err.Error()})
			return
		}
		tokenEnc, err := util.Encrypt(h.cfg.SecretKey, token)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "令牌加密失败"})
			return
		}
		m.TokenEnc = tokenEnc
		m.Username = username
	}
	if err := h.db.Save(&m).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "更新配置失败"})
		return
	}
	c.JSON(http.StatusOK, toDTO(&m))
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
	src.ID = 0
	src.Name = src.Name + " - 副本"
	if err := h.db.Create(&src).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "复制失败"})
		return
	}
	c.JSON(http.StatusOK, toDTO(&src))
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
