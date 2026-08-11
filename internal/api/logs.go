package api

import (
	"net/http"
	"strconv"

	"go-alist-strm/internal/services/logger"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type LogHandler struct {
	db  *gorm.DB
	log *logger.Service
}

func NewLogHandler(db *gorm.DB, log *logger.Service) *LogHandler {
	return &LogHandler{db: db, log: log}
}

func (h *LogHandler) Register(r *gin.RouterGroup, auth gin.HandlerFunc) {
	g := r.Group("", auth)
	g.GET("/logs", h.query)
}

// query 分页日志：?config_id=&task_id=&before_id=&page_size=（默认 100）
func (h *LogHandler) query(c *gin.Context) {
	pageSize := 100
	if v := c.Query("page_size"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 && n <= 500 {
			pageSize = n
		}
	}
	var before uint64
	if v := c.Query("before_id"); v != "" {
		before, _ = strconv.ParseUint(v, 10, 64)
	}

	var configID *uint
	if v := c.Query("config_id"); v != "" {
		if n, err := strconv.ParseUint(v, 10, 64); err == nil && n > 0 {
			id := uint(n)
			configID = &id
		}
	}
	taskID := c.Query("task_id")

	logs, err := h.log.Query(configID, taskID, uint(before), pageSize)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "查询日志失败"})
		return
	}
	c.JSON(http.StatusOK, logs)
}
