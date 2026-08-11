package migrate

import (
	"database/sql"
	"fmt"
	"os"
	"strings"

	"go-alist-strm/internal/config"
	"go-alist-strm/internal/database"
	"go-alist-strm/internal/models"
	"go-alist-strm/internal/util"
)

// OldConfig 旧库 config 表行
type OldConfig struct {
	ConfigID              int
	ConfigName            string
	URL                   string
	Username              string
	Password              string
	RootPath              string
	TargetDirectory       string
	DownloadEnabled       int
	DownloadIntervalRange string
	DownloadMinInterval   int
	DownloadMaxInterval   int
	UpdateMode            string
}

// Run 从旧版 config.db 迁移到新库（幂等）
// 用法: server migrate --from <旧config.db路径>
func Run(oldDBPath string, cfg *config.Config) int {
	if _, err := os.Stat(oldDBPath); err != nil {
		fmt.Printf("旧数据库不存在: %s\n", oldDBPath)
		return 1
	}

	oldDB, err := sql.Open("sqlite", oldDBPath)
	if err != nil {
		fmt.Printf("打开旧数据库失败: %v\n", err)
		return 1
	}
	defer oldDB.Close()

	// 旧库表结构校验
	var hasConfig, hasUser bool
	rows, err := oldDB.Query("SELECT name FROM sqlite_master WHERE type='table'")
	if err != nil {
		fmt.Printf("读取旧库表失败: %v\n", err)
		return 1
	}
	for rows.Next() {
		var name string
		rows.Scan(&name)
		if name == "config" {
			hasConfig = true
		}
		if name == "user_config" {
			hasUser = true
		}
	}
	rows.Close()
	if !hasConfig {
		fmt.Println("旧库缺少 config 表，不是有效的 alist-strm 数据库")
		return 1
	}

	// 初始化新库
	newDB, err := database.Init(cfg)
	if err != nil {
		fmt.Printf("初始化新库失败: %v\n", err)
		return 1
	}

	// 用户凭证迁移
	migratedUser := false
	if hasUser {
		var username, passwordHash string
		err := oldDB.QueryRow("SELECT username, password FROM user_config LIMIT 1").Scan(&username, &passwordHash)
		if err == nil && username != "" {
			var count int64
			newDB.Model(&models.User{}).Count(&count)
			if count == 0 {
				user := models.User{Username: username, PasswordHash: passwordHash}
				if err := newDB.Create(&user).Error; err == nil {
					fmt.Printf("用户已迁移: %s（原密码可继续登录，旧 werkzeug hash 兼容校验）\n", username)
					migratedUser = true
				} else {
					fmt.Printf("用户迁移失败: %v\n", err)
				}
			} else {
				fmt.Println("新库已有用户，跳过用户迁移")
			}
		}
	}
	if !migratedUser {
		fmt.Println("提示：旧库无用户数据，部署后请先注册账号")
	}

	// 配置迁移
	rows2, err := oldDB.Query(`SELECT config_id, config_name, url, username, password, rootpath,
		target_directory, download_enabled, download_interval_range, update_mode FROM config`)
	if err != nil {
		fmt.Printf("读取旧配置失败: %v\n", err)
		return 1
	}
	defer rows2.Close()

	type parsed struct {
		old   OldConfig
		valid bool
		skip  string
	}
	var items []parsed
	for rows2.Next() {
		var o OldConfig
		var interval sql.NullString
		if err := rows2.Scan(&o.ConfigID, &o.ConfigName, &o.URL, &o.Username, &o.Password,
			&o.RootPath, &o.TargetDirectory, &o.DownloadEnabled, &interval, &o.UpdateMode); err != nil {
			fmt.Printf("跳过一条无法读取的配置: %v\n", err)
			continue
		}
		if o.UpdateMode == "" {
			o.UpdateMode = "incremental"
		}
		o.DownloadIntervalRange = interval.String
		item := parsed{old: o, valid: true}
		// 解析间隔 "min-max"
		parts := strings.FieldsFunc(o.DownloadIntervalRange, func(r rune) bool { return r == '-' || r == ',' })
		if len(parts) != 2 {
			item.valid = false
			item.skip = fmt.Sprintf("下载间隔格式异常: %q", o.DownloadIntervalRange)
		} else {
			var a, b int
			if _, err1 := fmt.Sscanf(parts[0], "%d", &a); err1 != nil {
				item.valid = false
				item.skip = fmt.Sprintf("下载间隔解析失败: %q", o.DownloadIntervalRange)
			} else {
				fmt.Sscanf(parts[1], "%d", &b)
				item.old.DownloadMinInterval, item.old.DownloadMaxInterval = a, b
			}
		}
		items = append(items, item)
	}

	// 幂等：新库已有配置则跳过
	var existing int64
	newDB.Model(&models.Config{}).Count(&existing)
	if existing > 0 {
		fmt.Printf("新库已有 %d 条配置，跳过配置导入（如需重新导入请先清空新库）\n", existing)
		return 0
	}

	imported, failed := 0, 0
	for _, it := range items {
		if !it.valid {
			fmt.Printf("  跳过配置 %d「%s」: %s\n", it.old.ConfigID, it.old.ConfigName, it.skip)
			failed++
			continue
		}
		enc, err := util.Encrypt(cfg.SecretKey, it.old.Password)
		if err != nil {
			fmt.Printf("  跳过配置 %d「%s」: 密码加密失败 %v\n", it.old.ConfigID, it.old.ConfigName, err)
			failed++
			continue
		}
		m := models.Config{
			Name:                it.old.ConfigName,
			URL:                 it.old.URL,
			Username:            it.old.Username,
			PasswordEnc:         enc,
			RootPath:            it.old.RootPath,
			TargetDirectory:     it.old.TargetDirectory,
			DownloadEnabled:     it.old.DownloadEnabled != 0,
			DownloadMinInterval: it.old.DownloadMinInterval,
			DownloadMaxInterval: it.old.DownloadMaxInterval,
			UpdateMode:          it.old.UpdateMode,
		}
		if err := newDB.Create(&m).Error; err != nil {
			fmt.Printf("  导入失败 %d「%s」: %v\n", it.old.ConfigID, it.old.ConfigName, err)
			failed++
			continue
		}
		imported++
		fmt.Printf("  已导入 %d「%s」 (间隔 %d-%ds, %s, 下载:%v)\n",
			m.ID, m.Name, m.DownloadMinInterval, m.DownloadMaxInterval, m.UpdateMode, m.DownloadEnabled)
	}

	fmt.Printf("\n迁移完成：成功 %d 条，跳过/失败 %d 条\n", imported, failed)
	return 0
}
