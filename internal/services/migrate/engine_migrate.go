package migrate

import (
	"fmt"
	"log"

	"strm-tools/internal/models"

	"gorm.io/gorm"
)

// MigrateConfigsToEngine 幂等迁移：把 Config 上遗留的 (url, username, token_enc) 抽取为 Engine 实体。
// 仅处理 engine_id 为空（0 或 NULL，AutoMigrate 新加列初值为 NULL）且 token_enc 非空的行；
// 按 (url, token_enc, username) 分组建引擎（密文直接复制，同库同 SECRET_KEY 无需解密），再回填 configs.engine_id。
// 重复启动不重复建（engine_id 非空条件）；无 token 的旧配置保持 engine_id 为空，运行时提示"未配置引擎"。
// 整体放在单事务中：建引擎与回填要么全部成功要么全部回滚，避免中途崩溃后重启对同一 key 重复建引擎。
func MigrateConfigsToEngine(db *gorm.DB) error {
	return db.Transaction(func(tx *gorm.DB) error {
		var rows []models.Config
		if err := tx.Select("id", "url", "username", "token_enc").
			Where("(engine_id = ? OR engine_id IS NULL) AND token_enc != ''", 0).
			Find(&rows).Error; err != nil {
			return err
		}
		if len(rows) == 0 {
			return nil
		}

		// 分组键 (url, token_enc, username)：同引擎的多条配置共享一个 Engine 记录
		type key struct{ url, username, tokenEnc string }
		engineByKey := map[key]*models.Engine{}
		configEngineID := map[uint]uint{} // configID -> engineID

		for i := range rows {
			r := &rows[i]
			k := key{r.URL, r.Username, r.TokenEnc}
			eng, ok := engineByKey[k]
			if !ok {
				name := r.URL + " (迁移)"
				if runes := []rune(name); len(runes) > 128 {
					name = string(runes[:128]) // Name 列 size:128，截断超长地址
				}
				eng = &models.Engine{
					Name:     name,
					URL:      r.URL,
					Username: r.Username,
					TokenEnc: r.TokenEnc,
				}
				if err := tx.Create(eng).Error; err != nil {
					return fmt.Errorf("创建引擎失败: %w", err)
				}
				engineByKey[k] = eng
			}
			configEngineID[r.ID] = eng.ID
		}

		for configID, engineID := range configEngineID {
			if err := tx.Model(&models.Config{}).Where("id = ?", configID).
				Update("engine_id", engineID).Error; err != nil {
				return fmt.Errorf("回填配置 %d 的 engine_id 失败: %w", configID, err)
			}
		}

		log.Printf("引擎迁移完成：%d 个配置回填到 %d 个引擎", len(configEngineID), len(engineByKey))
		return nil
	})
}
