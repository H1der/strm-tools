package logger

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"strm-tools/internal/models"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

func newTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "test.db")), &gorm.Config{
		Logger: gormlogger.Default.LogMode(gormlogger.Silent),
	})
	if err != nil {
		t.Fatalf("初始化测试数据库失败: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("获取底层连接池失败: %v", err)
	}
	// 关闭底层连接池，释放 db 文件锁（Windows 下 TempDir 清理要求）
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.AutoMigrate(&models.Log{}); err != nil {
		t.Fatalf("迁移测试数据库失败: %v", err)
	}
	return db
}

func insertLog(t *testing.T, db *gorm.DB, msg string, createdAt time.Time) {
	t.Helper()
	if err := db.Create(&models.Log{TaskID: "task-1", Level: "info", Message: msg, CreatedAt: createdAt}).Error; err != nil {
		t.Fatalf("写入日志失败: %v", err)
	}
}

// 保留期内的日志保留，超期日志删除；retentionDays <= 0 不清理
func TestCleanupRetentionDays(t *testing.T) {
	db := newTestDB(t)
	svc := New(db)
	now := time.Now()

	insertLog(t, db, "old-40d", now.AddDate(0, 0, -40))
	insertLog(t, db, "old-31d", now.AddDate(0, 0, -31))
	insertLog(t, db, "keep-29d", now.AddDate(0, 0, -29))
	insertLog(t, db, "keep-now", now)

	n, err := svc.Cleanup(30)
	if err != nil {
		t.Fatalf("清理失败: %v", err)
	}
	if n != 2 {
		t.Fatalf("删除条数 = %d，期望 2", n)
	}
	var remain []models.Log
	if err := db.Order("id").Find(&remain).Error; err != nil {
		t.Fatal(err)
	}
	if len(remain) != 2 {
		t.Fatalf("剩余条数 = %d，期望 2", len(remain))
	}
	if remain[0].Message != "keep-29d" || remain[1].Message != "keep-now" {
		t.Fatalf("剩余日志内容不符合预期: %s, %s", remain[0].Message, remain[1].Message)
	}
}

func TestCleanupDisabled(t *testing.T) {
	db := newTestDB(t)
	svc := New(db)
	insertLog(t, db, "old", time.Now().AddDate(0, 0, -400))

	n, err := svc.Cleanup(0)
	if err != nil {
		t.Fatalf("清理失败: %v", err)
	}
	if n != 0 {
		t.Fatalf("保留期 0 不应删除，实际删除 %d", n)
	}
	var count int64
	if err := db.Model(&models.Log{}).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("剩余条数 = %d，期望 1", count)
	}
}

// 跨多批删完（验证分批循环不会漏删或死循环）
func TestCleanupBatched(t *testing.T) {
	orig := cleanupBatchSize
	cleanupBatchSize = 2
	t.Cleanup(func() { cleanupBatchSize = orig })

	db := newTestDB(t)
	svc := New(db)
	old := time.Now().AddDate(0, 0, -60)
	for i := 0; i < cleanupBatchSize*2+1; i++ {
		insertLog(t, db, "old", old)
	}
	n, err := svc.Cleanup(30)
	if err != nil {
		t.Fatalf("清理失败: %v", err)
	}
	if int(n) != cleanupBatchSize*2+1 {
		t.Fatalf("删除条数 = %d，期望 %d", n, cleanupBatchSize*2+1)
	}
}

// 页码式分页：倒序、翻页不重叠、total 反映筛选后的总数
func TestPagePagination(t *testing.T) {
	db := newTestDB(t)
	svc := New(db)
	now := time.Now()
	for i := 1; i <= 12; i++ {
		insertLog(t, db, fmt.Sprintf("msg-%02d", i), now)
	}

	first, total, err := svc.Page(nil, "", 1, 5)
	if err != nil {
		t.Fatalf("查询第 1 页失败: %v", err)
	}
	if total != 12 {
		t.Fatalf("total = %d，期望 12", total)
	}
	if len(first) != 5 {
		t.Fatalf("第 1 页条数 = %d，期望 5", len(first))
	}
	// 倒序：最新写入的在最前
	if first[0].Message != "msg-12" {
		t.Fatalf("第 1 页首条 = %s，期望 msg-12", first[0].Message)
	}

	second, _, err := svc.Page(nil, "", 2, 5)
	if err != nil {
		t.Fatalf("查询第 2 页失败: %v", err)
	}
	if len(second) != 5 {
		t.Fatalf("第 2 页条数 = %d，期望 5", len(second))
	}
	if second[0].ID >= first[len(first)-1].ID {
		t.Fatalf("第 2 页与第 1 页重叠：%d >= %d", second[0].ID, first[len(first)-1].ID)
	}

	last, _, err := svc.Page(nil, "", 3, 5)
	if err != nil {
		t.Fatalf("查询第 3 页失败: %v", err)
	}
	if len(last) != 2 {
		t.Fatalf("第 3 页条数 = %d，期望 2", len(last))
	}

	// 超出范围的页码返回空
	over, total, err := svc.Page(nil, "", 99, 5)
	if err != nil {
		t.Fatalf("查询越界页失败: %v", err)
	}
	if len(over) != 0 || total != 12 {
		t.Fatalf("越界页结果异常：条数 %d，total %d", len(over), total)
	}
}

// total 按 task_id 筛选，不受其他任务日志影响
func TestPageFilteredTotal(t *testing.T) {
	db := newTestDB(t)
	svc := New(db)
	now := time.Now()
	// insertLog 固定写 task-1；这里额外写 4 条其他任务日志
	for i := 0; i < 3; i++ {
		insertLog(t, db, "task-1", now)
	}
	for i := 0; i < 4; i++ {
		if err := db.Create(&models.Log{TaskID: "task-b", Level: "error", Message: "task-b", CreatedAt: now}).Error; err != nil {
			t.Fatal(err)
		}
	}

	logs, total, err := svc.Page(nil, "task-1", 1, 10)
	if err != nil {
		t.Fatalf("查询失败: %v", err)
	}
	if total != 3 || len(logs) != 3 {
		t.Fatalf("task-1 结果异常：total %d，条数 %d", total, len(logs))
	}

	// 不过滤时总数包含所有任务
	_, allTotal, err := svc.Page(nil, "", 1, 10)
	if err != nil {
		t.Fatalf("查询失败: %v", err)
	}
	if allTotal != 7 {
		t.Fatalf("全量 total = %d，期望 7", allTotal)
	}
}

// 缓冲写入：Log 先进内存，Flush 后落库（避免每条一次 fsync）
func TestLogBufferedUntilFlush(t *testing.T) {
	db := newTestDB(t)
	svc := New(db)
	svc.Log(0, "task-1", 0, "info", "hello %s", "world")

	var count int64
	if err := db.Model(&models.Log{}).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("Flush 前不应落库，实际 %d 条", count)
	}

	svc.Flush()
	if err := db.Model(&models.Log{}).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("Flush 后应落库 1 条，实际 %d", count)
	}

	var got models.Log
	if err := db.First(&got).Error; err != nil {
		t.Fatal(err)
	}
	if got.Message != "hello world" || got.TaskID != "task-1" || got.Level != "info" {
		t.Fatalf("日志内容异常: %+v", got)
	}
	if got.CreatedAt.IsZero() {
		t.Fatal("CreatedAt 未填充")
	}
}

// 攒够 logFlushSize 条自动刷盘（不再等定时器）
func TestLogAutoFlushOnBatchSize(t *testing.T) {
	orig := logFlushSize
	logFlushSize = 3
	t.Cleanup(func() { logFlushSize = orig })
	// 定时器调长，确保本用例只走批量触发路径
	origInterval := logFlushInterval
	logFlushInterval = time.Hour
	t.Cleanup(func() { logFlushInterval = origInterval })

	db := newTestDB(t)
	svc := New(db)
	for i := 0; i < 3; i++ {
		svc.Log(0, "task-1", 0, "info", "m%d", i)
	}

	var count int64
	if err := db.Model(&models.Log{}).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 3 {
		t.Fatalf("达到批大小的日志应自动落库，实际 %d 条", count)
	}
}

// 定时兜底刷盘：写入稀疏时也能在间隔内可见
func TestLogFlushLoopTicks(t *testing.T) {
	orig := logFlushInterval
	logFlushInterval = 20 * time.Millisecond
	t.Cleanup(func() { logFlushInterval = orig })

	db := newTestDB(t)
	svc := New(db)
	svc.Log(0, "task-1", 0, "info", "tick")

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		var count int64
		if err := db.Model(&models.Log{}).Count(&count).Error; err != nil {
			t.Fatal(err)
		}
		if count == 1 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("定时刷盘未生效：2 秒内日志仍未落库")
}

// Flush 幂等：无缓冲内容时直接返回，重复调用不多写
func TestFlushIdempotent(t *testing.T) {
	db := newTestDB(t)
	svc := New(db)
	svc.Log(0, "task-1", 0, "info", "once")
	svc.Flush()
	svc.Flush()
	var count int64
	if err := db.Model(&models.Log{}).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("重复 Flush 导致重复写入：%d 条", count)
	}
}
