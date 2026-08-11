package api

import (
	"net/http"

	"go-alist-strm/internal/models"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type SettingsHandler struct {
	db *gorm.DB
}

func NewSettingsHandler(db *gorm.DB) *SettingsHandler {
	return &SettingsHandler{db: db}
}

func (h *SettingsHandler) Register(r *gin.RouterGroup, auth gin.HandlerFunc) {
	g := r.Group("", auth)
	g.GET("/settings", h.get)
	g.PUT("/settings", h.update)
}

type settingsDTO struct {
	VideoFormats    string `json:"video_formats"`
	SubtitleFormats string `json:"subtitle_formats"`
	ImageFormats    string `json:"image_formats"`
	MetadataFormats string `json:"metadata_formats"`
	SizeThresholdMB int    `json:"size_threshold_mb"`
}

func (h *SettingsHandler) get(c *gin.Context) {
	var s models.Settings
	if err := h.db.First(&s).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "读取设置失败"})
		return
	}
	c.JSON(http.StatusOK, settingsDTO{
		VideoFormats:    s.VideoFormats,
		SubtitleFormats: s.SubtitleFormats,
		ImageFormats:    s.ImageFormats,
		MetadataFormats: s.MetadataFormats,
		SizeThresholdMB: s.SizeThresholdMB,
	})
}

func (h *SettingsHandler) update(c *gin.Context) {
	var req settingsDTO
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "参数错误"})
		return
	}
	var s models.Settings
	if err := h.db.First(&s).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "读取设置失败"})
		return
	}
	s.VideoFormats = req.VideoFormats
	s.SubtitleFormats = req.SubtitleFormats
	s.ImageFormats = req.ImageFormats
	s.MetadataFormats = req.MetadataFormats
	s.SizeThresholdMB = req.SizeThresholdMB
	if err := h.db.Save(&s).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "保存设置失败"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "设置已保存"})
}
