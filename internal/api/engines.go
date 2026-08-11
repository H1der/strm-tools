package api

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"strm-tools/internal/alist"
	"strm-tools/internal/config"
	"strm-tools/internal/models"
	"strm-tools/internal/util"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// EngineHandler alist/openlist 引擎管理（地址+令牌实体，可被多个任务引用）
type EngineHandler struct {
	db  *gorm.DB
	cfg *config.Config
}

func NewEngineHandler(db *gorm.DB, cfg *config.Config) *EngineHandler {
	return &EngineHandler{db: db, cfg: cfg}
}

func (h *EngineHandler) Register(r *gin.RouterGroup, auth gin.HandlerFunc) {
	g := r.Group("", auth)
	g.GET("/engines", h.list)
	g.POST("/engines", h.create)
	g.PUT("/engines/:id", h.update)
	g.DELETE("/engines/:id", h.delete)
	g.GET("/engines/:id/fs", h.listFS)
}

type engineDTO struct {
	ID       uint   `json:"id"`
	Name     string `json:"name"`
	URL      string `json:"url"`
	Username string `json:"username"`
}

// engineReq 令牌仅写入，永不返回明文
type engineReq struct {
	Name  string `json:"name" binding:"required"`
	URL   string `json:"url" binding:"required"`
	Token string `json:"token"`
}

func toEngineDTO(m *models.Engine) engineDTO {
	return engineDTO{ID: m.ID, Name: m.Name, URL: m.URL, Username: m.Username}
}

func (h *EngineHandler) list(c *gin.Context) {
	var engines []models.Engine
	if err := h.db.Order("id ASC").Find(&engines).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "查询引擎失败"})
		return
	}
	out := make([]engineDTO, 0, len(engines))
	for i := range engines {
		out = append(out, toEngineDTO(&engines[i]))
	}
	c.JSON(http.StatusOK, out)
}

func (h *EngineHandler) create(c *gin.Context) {
	var req engineReq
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
	m := models.Engine{Name: strings.TrimSpace(req.Name), URL: req.URL, Username: username, TokenEnc: tokenEnc}
	if err := h.db.Create(&m).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "创建引擎失败"})
		return
	}
	c.JSON(http.StatusOK, toEngineDTO(&m))
}

func (h *EngineHandler) update(c *gin.Context) {
	id := parseID(c)
	var req engineReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "参数不完整或不合法"})
		return
	}
	var m models.Engine
	if err := h.db.First(&m, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": "引擎不存在"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "查询失败"})
		return
	}
	req.URL = normalizeURL(req.URL)
	token := strings.TrimSpace(req.Token)

	// 编辑保护：修改地址时必须提供新令牌（防通过改地址窃取令牌）
	if req.URL != normalizeURL(m.URL) && token == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "修改地址必须提供新令牌"})
		return
	}
	m.Name = strings.TrimSpace(req.Name)
	m.URL = req.URL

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
		c.JSON(http.StatusInternalServerError, gin.H{"error": "更新引擎失败"})
		return
	}
	c.JSON(http.StatusOK, toEngineDTO(&m))
}

func (h *EngineHandler) delete(c *gin.Context) {
	id := parseID(c)
	// 删除保护：仍有任务引用则拒绝
	var count int64
	if err := h.db.Model(&models.Task{}).Where("engine_id = ?", id).Count(&count).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "查询任务引用失败"})
		return
	}
	if count > 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("仍有 %d 个任务使用该引擎，请先解除引用", count)})
		return
	}
	if err := h.db.Delete(&models.Engine{}, id).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "删除引擎失败"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "已删除"})
}

// listFS 引擎目录浏览（任务表单树形选择器用）：GET /api/engines/:id/fs?path=/存储名/目录
// path 为解码后的远程路径（根目录为空串）；返回仅目录项 {name, is_dir, path}，
// 子路径 = path + "/" + name（解码语义，前端直接回填 /dav + path）。
func (h *EngineHandler) listFS(c *gin.Context) {
	id := parseID(c)
	var engine models.Engine
	if err := h.db.First(&engine, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "引擎不存在，请刷新后重试"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "查询引擎失败"})
		return
	}
	token, err := util.Decrypt(h.cfg.SecretKey, engine.TokenEnc)
	if err != nil || token == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": fmt.Sprintf("引擎「%s」缺少令牌或令牌无效，请编辑引擎重新填写", engine.Name)})
		return
	}

	// 防注入：PathUnescape 后再拼接 /dav 前缀（客户端内部会再次解码）
	rawPath := c.Query("path")
	path, err := url.PathUnescape(strings.TrimSpace(rawPath))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "路径参数非法"})
		return
	}
	path = strings.TrimSuffix(path, "/")

	ac := alist.New(engine.URL, token)
	entries, err := ac.List(c.Request.Context(), "/dav"+path)
	if err != nil {
		status := http.StatusBadRequest
		if strings.Contains(err.Error(), "401") || strings.Contains(err.Error(), "令牌") {
			status = http.StatusUnauthorized
		}
		c.JSON(status, gin.H{"error": "目录浏览失败: " + err.Error()})
		return
	}

	dirs := make([]gin.H, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir {
			continue // 树形选择器只列目录
		}
		childPath := path + "/" + e.Name
		dirs = append(dirs, gin.H{"name": e.Name, "is_dir": true, "path": childPath})
	}
	c.JSON(http.StatusOK, gin.H{"path": path, "entries": dirs})
}
