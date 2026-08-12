package migrate

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"

	"strm-tools/internal/models"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// legacyTaskRow 旧版定时任务行（config_id 非空 = 迁移前引用配置的任务）
type legacyTaskRow struct {
	ID            string
	ConfigID      uint
	TaskMode      string
	CronExpr      string
	IntervalType  string
	IntervalValue string
	Enabled       bool
	LastRunAt     *time.Time
	NextRunAt     *time.Time
}

// MigrateConfigsAndTasksToTask 幂等迁移：把旧 Config 与旧定时任务合并为统一 Task。
//
// 条件：无任何 Migrated 任务且 configs 表有记录。
// 步骤 1：configs → 新 Task（strm_creation、无定时、停用，ConfigOriginID=config.id），
//         建 configID→taskID 映射；
// 步骤 2：旧定时任务行（有 config_id）→ 原地补齐引擎/路径/下载/更新模式字段，
//         校验模式任务 TargetTaskID = 映射的生成任务 id，置 ConfigOriginID；
// 步骤 3：缓存文件 webdav_directory_cache_{configID}.json → _{taskID}.json（失败忽略，
//         首次全量重建可接受）。
// 整体 DB 操作单事务；完成后所有涉及行置 Migrated=true，重启跳过（幂等）。
func MigrateConfigsAndTasksToTask(db *gorm.DB, cfgDir string) error {
	var migrated int64
	if err := db.Model(&models.Task{}).Where("migrated = ?", true).Count(&migrated).Error; err != nil {
		return err
	}
	if migrated > 0 {
		return nil // 已迁移过，幂等跳过
	}
	var configCount int64
	if err := db.Model(&models.Config{}).Count(&configCount).Error; err != nil {
		return err
	}
	if configCount == 0 {
		return nil // 无旧配置，无需迁移
	}

	// 旧定时任务先读入内存（同表迁移，避免与新建任务混同）。
	// 新库（新 Task 模型 AutoMigrate）无 config_id 列，说明不存在旧定时任务，跳过该查询。
	var legacy []legacyTaskRow
	if db.Migrator().HasColumn(&models.Task{}, "config_id") {
		if err := db.Model(&models.Task{}).Where("config_id != ?", 0).Scan(&legacy).Error; err != nil {
			return err
		}
	}

	// 步骤 1 + 2：单事务
	taskIDByConfig := map[uint]string{}
	if err := db.Transaction(func(tx *gorm.DB) error {
		var configs []models.Config
		if err := tx.Order("id ASC").Find(&configs).Error; err != nil {
			return err
		}
		for i := range configs {
			c := &configs[i]
			t := models.Task{
				ID:                  uuid.NewString(),
				Name:                c.Name,
				EngineID:            c.EngineID,
				RootPath:            c.RootPath,
				TargetDirectory:     c.TargetDirectory,
				DownloadEnabled:     c.DownloadEnabled,
				DownloadMinInterval: c.DownloadMinInterval,
				DownloadMaxInterval: c.DownloadMaxInterval,
				UpdateMode:          c.UpdateMode,
				TaskMode:            "strm_creation",
				Enabled:             false, // 旧配置无定时，仅手动运行
				ConfigOriginID:      c.ID,
				Migrated:            true,
			}
			if err := tx.Create(&t).Error; err != nil {
				return fmt.Errorf("创建迁移任务失败（config %d）: %w", c.ID, err)
			}
			taskIDByConfig[c.ID] = t.ID
		}

		// 步骤 2：旧定时任务行原地补齐引擎/路径/下载/更新模式字段
		for _, row := range legacy {
			taskID, ok := taskIDByConfig[row.ConfigID]
			if !ok {
				continue // 对应配置已不存在（运行时提示未关联引擎）
			}
			var c models.Config
			if err := tx.Select("engine_id", "root_path", "target_directory",
				"download_enabled", "download_min_interval", "download_max_interval", "update_mode").
				First(&c, row.ConfigID).Error; err != nil {
				continue
			}
			updates := map[string]any{
				"engine_id":             c.EngineID,
				"root_path":             c.RootPath,
				"target_directory":      c.TargetDirectory,
				"download_enabled":      c.DownloadEnabled,
				"download_min_interval": c.DownloadMinInterval,
				"download_max_interval": c.DownloadMaxInterval,
				"update_mode":           c.UpdateMode,
				"config_origin_id":      c.ID,
				"migrated":              true,
			}
			if isValidationMode(row.TaskMode) {
				// 校验目标 = 该配置对应的生成任务
				updates["target_task_id"] = taskID
			}
			if err := tx.Model(&models.Task{}).Where("id = ?", row.ID).Updates(updates).Error; err != nil {
				return fmt.Errorf("迁移定时任务 %s 失败: %w", row.ID, err)
			}
		}
		return nil
	}); err != nil {
		return err
	}

	// 步骤 3：缓存文件重命名（config → task），失败忽略（首次全量重建）
	renamed := 0
	for configID, taskID := range taskIDByConfig {
		oldPath := filepath.Join(cfgDir, "cache", fmt.Sprintf("webdav_directory_cache_%d.json", configID))
		newPath := filepath.Join(cfgDir, "cache", fmt.Sprintf("webdav_directory_cache_%s.json", taskID))
		if err := os.Rename(oldPath, newPath); err == nil {
			renamed++
		}
	}
	log.Printf("任务迁移完成：%d 个旧配置 → 任务，%d 个定时任务合并，%d 个缓存文件重命名",
		len(taskIDByConfig), len(legacy), renamed)
	return nil
}

// isValidationMode 校验任务模式（校验模式下 TargetTaskID 指向生成任务）
func isValidationMode(m string) bool {
	return m == "strm_validation_quick" || m == "strm_validation_slow"
}

// MigrateRootPathStripDav 去掉存量任务 root_path 的 /dav 前缀（token 化后无 WebDAV 语义）。
// 幂等：无匹配行时无操作；新路径直接保存不带 /dav。
func MigrateRootPathStripDav(db *gorm.DB) error {
	res := db.Model(&models.Task{}).
		Where("root_path LIKE ?", "/dav/%").
		Update("root_path", gorm.Expr("SUBSTR(root_path, 5)"))
	if res.Error != nil {
		return fmt.Errorf("迁移 root_path 去除 /dav 前缀失败: %w", res.Error)
	}
	if res.RowsAffected > 0 {
		log.Printf("root_path 迁移完成：%d 个任务去除 /dav 前缀", res.RowsAffected)
	}
	return nil
}
