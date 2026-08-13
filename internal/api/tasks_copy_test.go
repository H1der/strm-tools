package api

import (
	"encoding/json"
	"net/http"
	"testing"

	"strm-tools/internal/models"

	"github.com/google/uuid"
)

// copyReq 构造 strm_copy 创建/更新请求体（默认合法）
func copyReq(overrides map[string]any) map[string]any {
	body := map[string]any{
		"name":             "复制任务",
		"task_mode":        "strm_copy",
		"engine_id":        1,
		"root_path":        "/movies",
		"target_directory": "D:\\out",
		"download_enabled": true,          // 应被清空（对该模式不适用）
		"update_mode":      "incremental", // 应被清空
		"sync_delete":      true,
		"concurrency":      4,
		"interval_type":    "daily",
		"interval_value":   "1",
		"enabled":          false,
	}
	for k, v := range overrides {
		body[k] = v
	}
	return body
}

// TestCopyModeIllegal 非法模式仍 400（oneof 白名单不含 strm_sync）
func TestCopyModeIllegal(t *testing.T) {
	db := newTestDB(t)
	r, token := newTestRouter(t, db, newTestScheduler(t, db))
	body := copyReq(map[string]any{"task_mode": "strm_sync"})
	w := doReq(r, http.MethodPost, "/api/tasks", token, body)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("非法模式应返回 400，实际 %d: %s", w.Code, w.Body.String())
	}
}

// TestCopyModeValidation 缺引擎/引擎不存在/缺远程路径/缺输出目录 → 400
func TestCopyModeValidation(t *testing.T) {
	db := newTestDB(t)
	r, token := newTestRouter(t, db, newTestScheduler(t, db))

	cases := []struct {
		name string
		body map[string]any
	}{
		{"缺引擎", copyReq(map[string]any{"engine_id": 0})},
		{"引擎不存在", copyReq(map[string]any{"engine_id": 999})},
		{"缺远程路径", copyReq(map[string]any{"root_path": ""})},
		{"缺输出目录", copyReq(map[string]any{"target_directory": "  "})},
	}
	for _, c := range cases {
		if w := doReq(r, http.MethodPost, "/api/tasks", token, c.body); w.Code != http.StatusBadRequest {
			t.Errorf("%s：应返回 400，实际 %d: %s", c.name, w.Code, w.Body.String())
		}
	}
}

// TestCopyModeCreateAndFieldClean 合法创建 → 200；SyncDelete 保留、下载开关/更新模式/校验目标被清空
func TestCopyModeCreateAndFieldClean(t *testing.T) {
	db := newTestDB(t)
	if err := db.Create(&models.Engine{Name: "引擎1", URL: "http://openlist:5244", Username: "tester"}).Error; err != nil {
		t.Fatal(err)
	}
	r, token := newTestRouter(t, db, newTestScheduler(t, db))

	body := copyReq(map[string]any{"target_task_id": uuid.NewString()}) // 校验目标应被清空
	w := doReq(r, http.MethodPost, "/api/tasks", token, body)
	if w.Code != http.StatusOK {
		t.Fatalf("合法 strm_copy 创建应返回 200，实际 %d: %s", w.Code, w.Body.String())
	}
	var dto struct {
		ID              string `json:"id"`
		SyncDelete      bool   `json:"sync_delete"`
		DownloadEnabled bool   `json:"download_enabled"`
		UpdateMode      string `json:"update_mode"`
		TargetTaskID    string `json:"target_task_id"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &dto); err != nil {
		t.Fatalf("解析响应失败: %v", err)
	}
	if !dto.SyncDelete {
		t.Error("DTO sync_delete 应为 true（复制模式保留）")
	}
	if dto.DownloadEnabled {
		t.Error("DTO download_enabled 应为 false（复制模式不适用）")
	}
	if dto.UpdateMode != "" {
		t.Errorf("DTO update_mode 应为空，实际 %q", dto.UpdateMode)
	}
	if dto.TargetTaskID != "" {
		t.Errorf("DTO target_task_id 应为空，实际 %q", dto.TargetTaskID)
	}

	// 库内断言
	var task models.Task
	if err := db.First(&task, "id = ?", dto.ID).Error; err != nil {
		t.Fatal(err)
	}
	if !task.SyncDelete {
		t.Error("库内 SyncDelete 应为 true")
	}
	if task.DownloadEnabled || task.UpdateMode != "" || task.TargetTaskID != nil {
		t.Errorf("库内不适用字段未清空: download_enabled=%v update_mode=%q target_task_id=%v",
			task.DownloadEnabled, task.UpdateMode, task.TargetTaskID)
	}
	if task.Concurrency != 4 {
		t.Errorf("库内 Concurrency = %d，期望 4", task.Concurrency)
	}
}

// TestCopyModeSyncDeleteNotLeaked 非复制模式提交 sync_delete 不应入库（strm_creation / 校验模式）
func TestCopyModeSyncDeleteNotLeaked(t *testing.T) {
	db := newTestDB(t)
	if err := db.Create(&models.Engine{Name: "引擎1", URL: "http://openlist:5244", Username: "tester"}).Error; err != nil {
		t.Fatal(err)
	}
	r, token := newTestRouter(t, db, newTestScheduler(t, db))

	// strm_creation 携带 sync_delete=true → 忽略
	body := copyReq(map[string]any{
		"task_mode": "strm_creation", "sync_delete": true,
		"download_enabled": true, "update_mode": "incremental",
	})
	w := doReq(r, http.MethodPost, "/api/tasks", token, body)
	if w.Code != http.StatusOK {
		t.Fatalf("strm_creation 创建应返回 200，实际 %d: %s", w.Code, w.Body.String())
	}
	var dto struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &dto); err != nil {
		t.Fatal(err)
	}
	var task models.Task
	if err := db.First(&task, "id = ?", dto.ID).Error; err != nil {
		t.Fatal(err)
	}
	if task.SyncDelete {
		t.Error("strm_creation 任务不应保留 SyncDelete")
	}
	if !task.DownloadEnabled || task.UpdateMode != "incremental" {
		t.Errorf("strm_creation 字段应正常入库: download_enabled=%v update_mode=%q",
			task.DownloadEnabled, task.UpdateMode)
	}

	// 校验模式 → 全字段清空（含 SyncDelete）；校验目标指向刚创建的 strm_creation 任务
	body = copyReq(map[string]any{
		"task_mode": "strm_validation_quick", "engine_id": 0,
		"root_path": "", "target_directory": "", "target_task_id": dto.ID,
		"sync_delete": true,
	})
	w = doReq(r, http.MethodPost, "/api/tasks", token, body)
	if w.Code != http.StatusOK {
		t.Fatalf("校验任务创建应返回 200，实际 %d: %s", w.Code, w.Body.String())
	}
	var dto2 struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &dto2); err != nil {
		t.Fatal(err)
	}
	var task2 models.Task
	if err := db.First(&task2, "id = ?", dto2.ID).Error; err != nil {
		t.Fatal(err)
	}
	if task2.SyncDelete || task2.DownloadEnabled || task2.EngineID != 0 {
		t.Errorf("校验任务模式字段应全部清空: sync_delete=%v download_enabled=%v engine_id=%d",
			task2.SyncDelete, task2.DownloadEnabled, task2.EngineID)
	}
}

// TestCopyModeUpdate 编辑切换模式：strm_copy → strm_creation 时 SyncDelete 清空
func TestCopyModeUpdate(t *testing.T) {
	db := newTestDB(t)
	if err := db.Create(&models.Engine{Name: "引擎1", URL: "http://openlist:5244", Username: "tester"}).Error; err != nil {
		t.Fatal(err)
	}
	r, token := newTestRouter(t, db, newTestScheduler(t, db))

	// 先创建 strm_copy
	w := doReq(r, http.MethodPost, "/api/tasks", token, copyReq(nil))
	if w.Code != http.StatusOK {
		t.Fatalf("创建失败: %d", w.Code)
	}
	var created struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}

	// 更新为 strm_creation（携带 sync_delete=true 应被忽略）
	body := copyReq(map[string]any{
		"task_mode": "strm_creation", "sync_delete": true,
		"download_enabled": true, "update_mode": "incremental",
	})
	w = doReq(r, http.MethodPut, "/api/tasks/"+created.ID, token, body)
	if w.Code != http.StatusOK {
		t.Fatalf("更新应返回 200，实际 %d: %s", w.Code, w.Body.String())
	}
	var task models.Task
	if err := db.First(&task, "id = ?", created.ID).Error; err != nil {
		t.Fatal(err)
	}
	if task.SyncDelete {
		t.Error("切回 strm_creation 后 SyncDelete 应清空")
	}
	if task.TaskMode != "strm_creation" || !task.DownloadEnabled {
		t.Errorf("更新未生效: mode=%q download_enabled=%v", task.TaskMode, task.DownloadEnabled)
	}

	// 再更新回 strm_copy：SyncDelete 可重新设置
	body = copyReq(nil)
	w = doReq(r, http.MethodPut, "/api/tasks/"+created.ID, token, body)
	if w.Code != http.StatusOK {
		t.Fatalf("更新回 strm_copy 应返回 200，实际 %d: %s", w.Code, w.Body.String())
	}
	if err := db.First(&task, "id = ?", created.ID).Error; err != nil {
		t.Fatal(err)
	}
	if !task.SyncDelete || task.DownloadEnabled || task.UpdateMode != "" {
		t.Errorf("strm_copy 字段集异常: sync_delete=%v download_enabled=%v update_mode=%q",
			task.SyncDelete, task.DownloadEnabled, task.UpdateMode)
	}
}
