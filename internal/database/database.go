package database

import (
	"os"
	"path/filepath"
	"strings"

	"strm-tools/internal/config"
	"strm-tools/internal/models"

	"github.com/glebarez/sqlite"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

// Init 按 DB_TYPE 初始化 GORM：sqlite（纯 Go 驱动）/ postgres
func Init(cfg *config.Config) (*gorm.DB, error) {
	var dialector gorm.Dialector
	switch cfg.DBType {
	case "postgres", "pg":
		dialector = postgres.Open(cfg.DSN)
	default:
		dsn := cfg.DSN
		// 相对路径自动解析到 CONFIG_DIR 下（Docker 默认 /config/config.db）
		if !filepath.IsAbs(dsn) {
			dsn = filepath.Join(cfg.ConfigDir, dsn)
		}
		// 自动创建数据库文件所在目录
		if dir := filepath.Dir(dsn); dir != "" && dir != "." {
			_ = os.MkdirAll(dir, 0o777)
		}
		// SQLite 并发优化：WAL 允许读写并发（任务运行期间日志写入不阻塞 API 查询），
		// busy_timeout 让写锁等待而非立刻报错
		if !strings.Contains(dsn, "?") {
			dsn += "?"
		} else {
			dsn += "&"
		}
		dsn += "_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)"
		dialector = sqlite.Open(dsn)
	}

	db, err := gorm.Open(dialector, &gorm.Config{
		Logger: gormlogger.Default.LogMode(gormlogger.Warn),
	})
	if err != nil {
		return nil, err
	}

	if err := db.AutoMigrate(
		&models.User{},
		&models.Engine{},
		&models.Config{},
		&models.Settings{},
		&models.Task{},
		&models.TaskRun{},
		&models.Log{},
		&models.InvalidTree{},
	); err != nil {
		return nil, err
	}

	// 初始化默认设置（单行）
	var settings models.Settings
	if err := db.First(&settings).Error; err == gorm.ErrRecordNotFound {
		settings = models.Settings{
			VideoFormats:    "mp4,mkv,avi",
			SubtitleFormats: "srt,ass,sub",
			ImageFormats:    "jpg,png",
			MetadataFormats: "nfo",
			SizeThresholdMB: 100,
		}
		if err := db.Create(&settings).Error; err != nil {
			return nil, err
		}
	}

	return db, nil
}
