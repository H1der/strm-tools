package api

import (
	"net/http"
	"strconv"

	"strm-tools/internal/services/logger"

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

// query 日志查询，两种模式：
//
//	页码式：?page=2&page_size=50 → 返回 {items, total, page, page_size}
//	游标式：?before_id=123&page_size=100 → 返回数组（增量加载）
//
// 公共筛选：?config_id=&task_id=
func (h *LogHandler) query(c *gin.Context) {
	pageSize := 100
	if v := c.Query("page_size"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 && n <= 500 {
			pageSize = n
		}
	}

	var configID *uint
	if v := c.Query("config_id"); v != "" {
		if n, err := strconv.ParseUint(v, 10, 64); err == nil && n > 0 {
			id := uint(n)
			configID = &id
		}
	}
	taskID := c.Query("task_id")

	// page 参数存在即为页码式分页
	if v := c.Query("page"); v != "" {
		page, err := strconv.Atoi(v)
		if err != nil || page < 1 {
			page = 1
		}
		logs, total, err := h.log.Page(configID, taskID, page, pageSize)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "查询日志失败"})
			return
		}
		c.JSON(http.StatusOK, gin.H{
			"items":     logs,
			"total":     total,
			"page":      page,
			"page_size": pageSize,
		})
		return
	}

	var before uint64
	if v := c.Query("before_id"); v != "" {
		before, _ = strconv.ParseUint(v, 10, 64)
	}

	logs, err := h.log.Query(configID, taskID, uint(before), pageSize)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "查询日志失败"})
		return
	}
	c.JSON(http.StatusOK, logs)
}
