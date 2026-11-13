package models

import "time"

// User 单用户账号（保留多用户扩展性）
type User struct {
	ID           uint   `gorm:"primaryKey"`
	Username     string `gorm:"uniqueIndex;size:64"`
	PasswordHash string `gorm:"size:255"`
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// Engine alist/openlist 实例（地址+令牌），可被多个配置引用
type Engine struct {
	ID        uint   `gorm:"primaryKey"`
	Name      string `gorm:"size:128"` // 备注名，如"主库-OpenList"
	URL       string `gorm:"size:255"`
	Username  string `gorm:"size:128"` // /api/me 返回的用户名（展示用）
	TokenEnc  string `gorm:"size:512"` // AList 令牌 AES-256-GCM 密文
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Config AList 配置（对应旧版 config 表）
type Config struct {
	ID                  uint   `gorm:"primaryKey"`
	Name                string `gorm:"size:128"`
	EngineID            uint   `gorm:"index"` // 引用的引擎（唯一真相）
	URL                 string `gorm:"size:255"`    // 已迁至 engines，保留不读写
	Username            string `gorm:"size:128"`    // 已迁至 engines，保留不读写
	PasswordEnc         string `gorm:"size:512"`    // 保留列，不再写入；旧库数据不动
	TokenEnc            string `gorm:"size:512"`    // 已迁至 engines，保留不读写
	RootPath            string `gorm:"size:512"`
	TargetDirectory     string `gorm:"size:512"`
	DownloadEnabled     bool
	DownloadMinInterval int  // 秒
	DownloadMaxInterval int  // 秒
	UpdateMode          string `gorm:"size:16"` // incremental | full
	CreatedAt           time.Time
	UpdatedAt           time.Time
}

// Settings 脚本级设置（单行，对应旧版 user_config 的脚本配置部分）
type Settings struct {
	ID              uint `gorm:"primaryKey"`
	VideoFormats    string `gorm:"size:255"` // 逗号分隔
	SubtitleFormats string `gorm:"size:255"`
	ImageFormats    string `gorm:"size:255"`
	MetadataFormats string `gorm:"size:255"`
	SizeThresholdMB int
	UpdatedAt       time.Time
}

// Task 统一任务（原 Config 引擎/路径/下载/更新模式 + 原 Task 模式/定时合并）
type Task struct {
	ID        string `gorm:"primaryKey;size:36"` // uuid
	Name      string `gorm:"size:128"`
	// 引擎与路径（原 Config）
	EngineID            uint   `gorm:"index"`
	RootPath            string `gorm:"size:512"` // /dav/... 语义（与 strm 层一致）
	TargetDirectory     string `gorm:"size:512"` // 本地输出目录（手写）
	DownloadEnabled     bool
	DownloadMinInterval int // 秒
	DownloadMaxInterval int // 秒
	Concurrency         int // 并发遍历 worker 数（0 = 默认 8，上限 64）
	UpdateMode          string `gorm:"size:16"` // incremental | full
	SyncDelete          bool   // strm_copy 模式：同步删除开关（默认 false = 仅新增，开启后删除本地多余 .strm）
	// 模式与定时（原 Task）
	TaskMode     string `gorm:"size:32"` // strm_creation | strm_validation_quick | strm_validation_slow | strm_copy
	TargetTaskID *string `gorm:"size:36"` // 校验模式：校验目标（生成任务）
	CronExpr     string `gorm:"size:64"`
	IntervalType string `gorm:"size:16"` // minute|hourly|daily|weekly|monthly|custom
	IntervalValue string `gorm:"size:8"`
	Enabled      bool
	LastRunAt    *time.Time
	NextRunAt    *time.Time
	// 迁移溯源（幂等标记）
	ConfigOriginID uint `gorm:"index"` // 迁移前 config id（0 = 新建任务）
	Migrated       bool // 迁移完成标记（旧 Config + 旧定时任务 → 任务合并完成）
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// TaskRun 任务运行记录
type TaskRun struct {
	ID         uint   `gorm:"primaryKey"`
	TaskID     string `gorm:"index;size:36"`
	ConfigID   uint   `gorm:"index"`
	StartedAt  time.Time
	FinishedAt *time.Time
	Status     string `gorm:"size:16"` // running | success | failed
	Error      string `gorm:"type:text"`
}

// Log 运行日志（DB 化，分页查询）
type Log struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	ConfigID  uint      `gorm:"index" json:"config_id"`
	TaskID    string    `gorm:"index;size:36" json:"task_id"`
	RunID     uint      `gorm:"index" json:"run_id"`
	Level     string    `gorm:"size:8" json:"level"`
	Message   string    `gorm:"type:text" json:"message"`
	CreatedAt time.Time `gorm:"index" json:"created_at"` // 保留期清理按此列删除，需索引
}

// InvalidTree STRM 失效目录树（对应旧版 invalid_file_trees/*.json）
type InvalidTree struct {
	ID        uint   `gorm:"primaryKey"`
	TaskID    string `gorm:"index;size:36"`
	ConfigID  uint   `gorm:"index"` // 保留列，不再写入
	Directory string `gorm:"size:512"`
	Reason    string `gorm:"size:255"`
	TreeJSON  string `gorm:"type:text"`
	CreatedAt time.Time
}
