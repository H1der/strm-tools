package main

import (
	"log"

	"strm-tools/internal/api"
	"strm-tools/internal/auth"
	"strm-tools/internal/config"
	"strm-tools/internal/services/logger"
	"strm-tools/internal/services/runner"
	"strm-tools/internal/services/scheduler"
	"strm-tools/internal/services/strmcopy"
	"strm-tools/internal/services/validator"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// registerAPIRoutes 注册全部 API 路由：
// 认证（无鉴权）+ 业务模块（JWT 鉴权），并组装 runner → validator → strmcopy → scheduler 执行链
func registerAPIRoutes(r *gin.RouterGroup, db *gorm.DB, cfg *config.Config) {
	mgr := auth.NewManager(cfg.SecretKey)
	api.NewAuthHandler(db, mgr, cfg).Register(r)

	// 执行链：runner（STRM 生成）→ validator（校验）→ strmcopy（strm 复制）→ scheduler（定时调度）
	run := runner.New(db, cfg)
	val := validator.New(db, run, cfg.ConfigDir)
	copySvc := strmcopy.New(db, cfg)
	sched := scheduler.New(db, run, val, copySvc, cfg.Timezone)
	if err := sched.LoadAll(); err != nil {
		log.Fatalf("加载定时任务失败: %v", err)
	}

	logSvc := logger.New(db)
	authMW := api.JWTAuth(mgr)

	api.NewEngineHandler(db, cfg).Register(r, authMW)
	api.NewTaskHandler(db, sched).Register(r, authMW)
	api.NewSettingsHandler(db).Register(r, authMW)
	api.NewInvalidHandler(db).Register(r, authMW)
	api.NewLocalFSHandler().Register(r, authMW)
	api.NewLogHandler(db, logSvc).Register(r, authMW)
	api.NewToolsHandler(logSvc).Register(r, authMW)
}
