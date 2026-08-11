package api

import (
	"errors"
	"net/http"
	"strconv"

	"go-alist-strm/internal/models"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type InvalidHandler struct {
	db *gorm.DB
}

func NewInvalidHandler(db *gorm.DB) *InvalidHandler {
	return &InvalidHandler{db: db}
}

func (h *InvalidHandler) Register(r *gin.RouterGroup, auth gin.HandlerFunc) {
	g := r.Group("", auth)
	g.GET("/invalid", h.list)
	g.GET("/invalid/:id", h.get)
	g.DELETE("/invalid/:id", h.delete)
}

// list 失效目录树列表（最新在前）
func (h *InvalidHandler) list(c *gin.Context) {
	var items []models.InvalidTree
	if err := h.db.Order("id DESC").Find(&items).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "查询失败"})
		return
	}
	out := make([]gin.H, 0, len(items))
	for _, it := range items {
		var cfg models.Config
		cfgName := ""
		if err := h.db.Select("name").First(&cfg, it.ConfigID).Error; err == nil {
			cfgName = cfg.Name
		}
		out = append(out, gin.H{
			"id":            it.ID,
			"config_id":     it.ConfigID,
			"config_name":   cfgName,
			"directory":     it.Directory,
			"reason":        it.Reason,
			"created_at":    it.CreatedAt,
		})
	}
	c.JSON(http.StatusOK, out)
}

// get 查看失效目录树 JSON
func (h *InvalidHandler) get(c *gin.Context) {
	id, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	var it models.InvalidTree
	if err := h.db.First(&it, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": "记录不存在"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "查询失败"})
		return
	}
	c.Header("Content-Type", "application/json")
	c.String(http.StatusOK, it.TreeJSON)
}

// delete 删除失效记录
func (h *InvalidHandler) delete(c *gin.Context) {
	id, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	if err := h.db.Delete(&models.InvalidTree{}, id).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "删除失败"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "已删除"})
}
