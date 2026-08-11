package api

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"strm-tools/internal/config"
	"strm-tools/internal/models"
	"strm-tools/internal/util"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// EngineHandler alist/openlist 引擎管理（地址+令牌实体，可被多个配置引用）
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
	// 删除保护：仍有配置引用则拒绝
	var count int64
	if err := h.db.Model(&models.Config{}).Where("engine_id = ?", id).Count(&count).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "查询配置引用失败"})
		return
	}
	if count > 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("仍有 %d 个配置使用该引擎，请先解除引用", count)})
		return
	}
	if err := h.db.Delete(&models.Engine{}, id).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "删除引擎失败"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "已删除"})
}
