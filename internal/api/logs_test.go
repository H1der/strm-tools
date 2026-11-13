package api

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"strm-tools/internal/auth"
	"strm-tools/internal/models"
	"strm-tools/internal/services/logger"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// newLogRouter 挂载日志路由，返回引擎与合法 token
func newLogRouter(t *testing.T, db *gorm.DB) (*gin.Engine, string) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	mgr := auth.NewManager("test-secret")
	NewLogHandler(db, logger.New(db)).Register(r.Group("/api"), JWTAuth(mgr))
	token, err := mgr.Generate("tester")
	if err != nil {
		t.Fatalf("生成测试 token 失败: %v", err)
	}
	return r, token
}

type logPageResp struct {
	Items    []models.Log `json:"items"`
	Total    int64        `json:"total"`
	Page     int          `json:"page"`
	PageSize int          `json:"page_size"`
}

// 页码式分页：?page=&page_size= 返回 items + total
func TestLogsPageMode(t *testing.T) {
	db := newTestDB(t)
	r, token := newLogRouter(t, db)
	now := time.Now()
	const n = 12
	for i := 1; i <= n; i++ {
		if err := db.Create(&models.Log{
			TaskID: "task-1", Level: "info",
			Message: fmt.Sprintf("msg-%02d", i), CreatedAt: now,
		}).Error; err != nil {
			t.Fatal(err)
		}
	}

	w := doReq(r, http.MethodGet, "/api/logs?page=1&page_size=5", token, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("状态码 = %d，期望 200，响应: %s", w.Code, w.Body.String())
	}
	var first logPageResp
	decodeJSON(t, w, &first)
	if first.Total != n {
		t.Fatalf("total = %d，期望 %d", first.Total, n)
	}
	if len(first.Items) != 5 || first.Page != 1 || first.PageSize != 5 {
		t.Fatalf("第 1 页异常：条数 %d，page %d，page_size %d", len(first.Items), first.Page, first.PageSize)
	}
	if first.Items[0].Message != "msg-12" {
		t.Fatalf("第 1 页首条 = %s，期望 msg-12（倒序）", first.Items[0].Message)
	}

	w = doReq(r, http.MethodGet, "/api/logs?page=3&page_size=5", token, nil)
	var third logPageResp
	decodeJSON(t, w, &third)
	if len(third.Items) != 2 { // 12 条 → 第 3 页剩 2 条
		t.Fatalf("第 3 页条数 = %d，期望 2", len(third.Items))
	}

	// 非法 page 归一到第 1 页
	w = doReq(r, http.MethodGet, "/api/logs?page=0&page_size=5", token, nil)
	var clamped logPageResp
	decodeJSON(t, w, &clamped)
	if clamped.Page != 1 || len(clamped.Items) != 5 {
		t.Fatalf("page=0 未归一：page %d，条数 %d", clamped.Page, len(clamped.Items))
	}
}

// 游标式接口保持数组返回（兼容增量加载）
func TestLogsCursorModeUnchanged(t *testing.T) {
	db := newTestDB(t)
	r, token := newLogRouter(t, db)
	now := time.Now()
	for i := 0; i < 3; i++ {
		if err := db.Create(&models.Log{TaskID: "t", Level: "info", Message: "m", CreatedAt: now}).Error; err != nil {
			t.Fatal(err)
		}
	}

	w := doReq(r, http.MethodGet, "/api/logs?page_size=10", token, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("状态码 = %d，响应: %s", w.Code, w.Body.String())
	}
	var rows []models.Log
	decodeJSON(t, w, &rows)
	if len(rows) != 3 {
		t.Fatalf("游标模式返回条数 = %d，期望 3（数组）", len(rows))
	}
}

// 未认证访问被拒绝
func TestLogsRequiresAuth(t *testing.T) {
	db := newTestDB(t)
	r, _ := newLogRouter(t, db)
	w := doReq(r, http.MethodGet, "/api/logs?page=1", "", nil)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("未认证状态码 = %d，期望 401", w.Code)
	}
}
