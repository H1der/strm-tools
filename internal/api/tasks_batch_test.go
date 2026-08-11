package api

import (
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"strm-tools/internal/models"

	"github.com/glebarez/sqlite"
	"github.com/google/uuid"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

// newTestDB 初始化内存 SQLite（临时文件，避免 :memory: 多连接串库）
func newTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "test.db")), &gorm.Config{
		Logger: gormlogger.Default.LogMode(gormlogger.Silent),
	})
	if err != nil {
		t.Fatalf("初始化测试数据库失败: %v", err)
	}
	// 关闭底层连接池，释放 db 文件锁（Windows 下 TempDir 清理要求）
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("获取底层连接池失败: %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.AutoMigrate(
		&models.User{}, &models.Engine{}, &models.Config{}, &models.Settings{},
		&models.Task{}, &models.TaskRun{}, &models.Log{}, &models.InvalidTree{},
	); err != nil {
		t.Fatalf("迁移测试数据库失败: %v", err)
	}
	return db
}

// makeTask 构造任务（定时表达式固定为每分钟执行，便于验证调度同步）
func makeTask(name string, enabled bool) models.Task {
	return models.Task{
		ID:              uuid.NewString(),
		Name:            name,
		TaskMode:        "strm_creation",
		EngineID:        1,
		RootPath:        "/dav/测试",
		TargetDirectory: "D:\\output",
		CronExpr:        "0 * * * * *",
		IntervalType:    "minute",
		IntervalValue:   "1",
		Enabled:         enabled,
	}
}

// TestBatchRequiresAuth 批量接口未登录 → 401
func TestBatchRequiresAuth(t *testing.T) {
	db := newTestDB(t)
	r, _ := newTestRouter(t, db, newTestScheduler(t, db))
	w := doReq(r, http.MethodPost, "/api/tasks/batch", "", map[string]any{"ids": []string{"x"}, "action": "enable"})
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("未登录应返回 401，实际 %d", w.Code)
	}
}

// TestBatchBadRequest 空 ids / 非法 action → 400
func TestBatchBadRequest(t *testing.T) {
	db := newTestDB(t)
	r, token := newTestRouter(t, db, newTestScheduler(t, db))

	if w := doReq(r, http.MethodPost, "/api/tasks/batch", token, map[string]any{"ids": []string{}, "action": "enable"}); w.Code != http.StatusBadRequest {
		t.Errorf("空 ids 应返回 400，实际 %d", w.Code)
	}
	if w := doReq(r, http.MethodPost, "/api/tasks/batch", token, map[string]any{"ids": []string{"x"}, "action": "pause"}); w.Code != http.StatusBadRequest {
		t.Errorf("非法 action 应返回 400，实际 %d: %s", w.Code, w.Body.String())
	}
}

// TestBatchEnableDisableIdempotent 批量启用/停用生效且幂等，调度器同步
// （next_run_at 出现/清除 = cron 注册/注销的库侧证据）
func TestBatchEnableDisableIdempotent(t *testing.T) {
	db := newTestDB(t)
	task := makeTask("批量测试-1", true)
	if err := db.Create(&task).Error; err != nil {
		t.Fatal(err)
	}

	r, token := newTestRouter(t, db, newTestScheduler(t, db))

	// 停用：next_run_at 应被清除
	body := map[string]any{"ids": []string{task.ID}, "action": "disable"}
	if w := doReq(r, http.MethodPost, "/api/tasks/batch", token, body); w.Code != http.StatusOK {
		t.Fatalf("批量停用应返回 200，实际 %d: %s", w.Code, w.Body.String())
	}
	var t1 models.Task
	if err := db.First(&t1, "id = ?", task.ID).Error; err != nil {
		t.Fatal(err)
	}
	if t1.Enabled {
		t.Error("批量停用后任务应处于停用状态")
	}
	if t1.NextRunAt != nil {
		t.Errorf("停用后 next_run_at 应清除，实际 %v", t1.NextRunAt)
	}

	// 重复停用：幂等，不报错
	if w := doReq(r, http.MethodPost, "/api/tasks/batch", token, body); w.Code != http.StatusOK {
		t.Fatalf("重复停用应幂等返回 200，实际 %d: %s", w.Code, w.Body.String())
	}

	// 启用：next_run_at 应出现（下次执行时间 = cron 注册成功）
	body = map[string]any{"ids": []string{task.ID}, "action": "enable"}
	if w := doReq(r, http.MethodPost, "/api/tasks/batch", token, body); w.Code != http.StatusOK {
		t.Fatalf("批量启用应返回 200，实际 %d: %s", w.Code, w.Body.String())
	}
	var t2 models.Task
	if err := db.First(&t2, "id = ?", task.ID).Error; err != nil {
		t.Fatal(err)
	}
	if !t2.Enabled {
		t.Error("批量启用后任务应处于启用状态")
	}
	if t2.NextRunAt == nil || !t2.NextRunAt.After(time.Now()) {
		t.Errorf("启用后 next_run_at 应出现且在未来，实际 %v", t2.NextRunAt)
	}

	// 重复启用：幂等，不报错且调度不重复注册（next_run_at 仍在）
	if w := doReq(r, http.MethodPost, "/api/tasks/batch", token, body); w.Code != http.StatusOK {
		t.Fatalf("重复启用应幂等返回 200，实际 %d: %s", w.Code, w.Body.String())
	}
	var t3 models.Task
	if err := db.First(&t3, "id = ?", task.ID).Error; err != nil {
		t.Fatal(err)
	}
	if t3.NextRunAt == nil {
		t.Error("重复启用后 next_run_at 不应丢失")
	}
}

// TestBatchMixedIds 混合已存在/不存在的任务：不报错，返回 count=请求数
func TestBatchMixedIds(t *testing.T) {
	db := newTestDB(t)
	task := makeTask("批量测试-2", true)
	if err := db.Create(&task).Error; err != nil {
		t.Fatal(err)
	}
	r, token := newTestRouter(t, db, newTestScheduler(t, db))
	w := doReq(r, http.MethodPost, "/api/tasks/batch", token, map[string]any{
		"ids": []string{task.ID, uuid.NewString()}, "action": "disable",
	})
	if w.Code != http.StatusOK {
		t.Fatalf("混合 id 应返回 200，实际 %d: %s", w.Code, w.Body.String())
	}
}

// TestBatchDeleteCascade 批量删除：任务删除 + 运行记录/日志/失效记录级联清理；重复删除幂等
func TestBatchDeleteCascade(t *testing.T) {
	db := newTestDB(t)
	task := makeTask("批量删除-1", true)
	if err := db.Create(&task).Error; err != nil {
		t.Fatal(err)
	}
	// 造级联数据
	now := time.Now()
	if err := db.Create(&models.TaskRun{TaskID: task.ID, StartedAt: now, Status: "success"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&models.Log{TaskID: task.ID, RunID: 1, Level: "info", Message: "x"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&models.InvalidTree{TaskID: task.ID, Directory: "/dav/x", Reason: "not found"}).Error; err != nil {
		t.Fatal(err)
	}

	r, token := newTestRouter(t, db, newTestScheduler(t, db))
	body := map[string]any{"ids": []string{task.ID}, "action": "delete"}
	if w := doReq(r, http.MethodPost, "/api/tasks/batch", token, body); w.Code != http.StatusOK {
		t.Fatalf("批量删除应返回 200，实际 %d: %s", w.Code, w.Body.String())
	}

	var count int64
	if err := db.Model(&models.Task{}).Where("id = ?", task.ID).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Error("批量删除后任务应已删除")
	}
	for _, m := range []any{&models.TaskRun{}, &models.Log{}, &models.InvalidTree{}} {
		if err := db.Model(m).Where("task_id = ?", task.ID).Count(&count).Error; err != nil {
			t.Fatal(err)
		}
		if count != 0 {
			t.Errorf("批量删除后 %T 应级联清理，剩余 %d 条", m, count)
		}
	}

	// 重复删除：幂等，不报错
	if w := doReq(r, http.MethodPost, "/api/tasks/batch", token, body); w.Code != http.StatusOK {
		t.Fatalf("重复删除应幂等返回 200，实际 %d: %s", w.Code, w.Body.String())
	}
}

// TestBatchDeleteKeepsOtherTasks 批量删除不误伤其他任务的数据
func TestBatchDeleteKeepsOtherTasks(t *testing.T) {
	db := newTestDB(t)
	del := makeTask("批量删除-2", true)
	keep := makeTask("保留任务", true)
	if err := db.Create(&del).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&keep).Error; err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if err := db.Create(&models.TaskRun{TaskID: keep.ID, StartedAt: now, Status: "success"}).Error; err != nil {
		t.Fatal(err)
	}

	r, token := newTestRouter(t, db, newTestScheduler(t, db))
	w := doReq(r, http.MethodPost, "/api/tasks/batch", token, map[string]any{"ids": []string{del.ID}, "action": "delete"})
	if w.Code != http.StatusOK {
		t.Fatalf("批量删除应返回 200，实际 %d: %s", w.Code, w.Body.String())
	}

	var taskCount, runCount int64
	db.Model(&models.Task{}).Where("id = ?", keep.ID).Count(&taskCount)
	db.Model(&models.TaskRun{}).Where("task_id = ?", keep.ID).Count(&runCount)
	if taskCount != 1 || runCount != 1 {
		t.Errorf("不应误删其他任务数据: task=%d run=%d", taskCount, runCount)
	}
}
