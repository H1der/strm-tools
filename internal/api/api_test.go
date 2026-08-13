package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"strm-tools/internal/auth"
	"strm-tools/internal/config"
	"strm-tools/internal/services/runner"
	"strm-tools/internal/services/scheduler"
	"strm-tools/internal/services/strmcopy"
	"strm-tools/internal/services/validator"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// newTestRouter 构造挂载了业务路由的 gin 引擎（JWT 认证），返回引擎与合法 token。
// sched 非空时注册任务路由（批量操作测试用）。
func newTestRouter(t *testing.T, db *gorm.DB, sched *scheduler.Service) (*gin.Engine, string) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	mgr := auth.NewManager("test-secret")
	apiGroup := r.Group("/api")
	NewLocalFSHandler().Register(apiGroup, JWTAuth(mgr))
	if sched != nil {
		NewTaskHandler(db, sched).Register(apiGroup, JWTAuth(mgr))
	}
	token, err := mgr.Generate("tester")
	if err != nil {
		t.Fatalf("生成测试 token 失败: %v", err)
	}
	return r, token
}

// newTestScheduler 构造内存调度器（测试批量操作的 cron 同步用）
func newTestScheduler(t *testing.T, db *gorm.DB) *scheduler.Service {
	t.Helper()
	cfg := &config.Config{ConfigDir: t.TempDir(), Timezone: "UTC"}
	run := runner.New(db, cfg)
	val := validator.New(db, run, cfg.ConfigDir)
	copySvc := strmcopy.New(db, cfg)
	return scheduler.New(db, run, val, copySvc, cfg.Timezone)
}

// doReq 发起请求；token 为空表示不携带 Authorization 头，body 为 nil 表示无请求体
func doReq(r *gin.Engine, method, path, token string, body any) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	var req *http.Request
	if body != nil {
		b, _ := json.Marshal(body)
		req = httptest.NewRequest(method, path, bytes.NewReader(b))
		req.Header.Set("Content-Type", "application/json")
	} else {
		req = httptest.NewRequest(method, path, nil)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	r.ServeHTTP(w, req)
	return w
}

// decodeJSON 解析响应体到 out（断言成功）
func decodeJSON(t *testing.T, w *httptest.ResponseRecorder, out any) {
	t.Helper()
	if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
		t.Fatalf("解析响应 JSON 失败: %v，响应: %s", err, w.Body.String())
	}
}
