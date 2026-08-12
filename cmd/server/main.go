package main

import (
	"embed"
	"io/fs"
	"log"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"strm-tools/internal/config"
	"strm-tools/internal/database"
	"strm-tools/internal/services/logger"
	"strm-tools/internal/services/migrate"

	"github.com/gin-gonic/gin"
)

//go:embed all:webdist
var webdist embed.FS

var version = "1.0.0"

func main() {
	// health 子命令：docker healthcheck 使用
	if len(os.Args) > 1 && os.Args[1] == "health" {
		os.Exit(0)
	}

	cfg := config.Load()

	db, err := database.Init(cfg)
	if err != nil {
		log.Fatalf("数据库初始化失败: %v", err)
	}

	// 幂等迁移：Config 遗留的地址+令牌抽取为 Engine 实体并回填 engine_id
	if err := migrate.MigrateConfigsToEngine(db); err != nil {
		log.Fatalf("引擎迁移失败: %v", err)
	}
	// 幂等迁移：旧 Config + 旧定时任务合并为统一 Task
	if err := migrate.MigrateConfigsAndTasksToTask(db, cfg.ConfigDir); err != nil {
		log.Fatalf("任务迁移失败: %v", err)
	}
	// 幂等迁移：存量任务 root_path 去除 /dav 前缀（token 化后无 WebDAV 语义）
	if err := migrate.MigrateRootPathStripDav(db); err != nil {
		log.Fatalf("root_path 迁移失败: %v", err)
	}

	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	r.Use(gin.Recovery())

	// 健康检查
	r.GET("/healthz", func(c *gin.Context) { c.String(http.StatusOK, "ok") })

	// API 路由（M2+ 逐步填充）
	api := r.Group("/api")
	registerAPIRoutes(api, db, cfg) // M2 实现

	// 内嵌前端（cmd/server/webdist 构建产物）
	sub, err := fs.Sub(webdist, "webdist")
	if err != nil {
		log.Fatalf("内嵌资源加载失败: %v", err)
	}
	r.NoRoute(func(c *gin.Context) {
		// API 404 原样返回
		if strings.HasPrefix(c.Request.URL.Path, "/api/") {
			c.JSON(http.StatusNotFound, gin.H{"error": "not found"})
			return
		}
		// 静态资源存在则直接返回，否则回退 index.html（SPA 路由）
		// 注意：不能用 FileFromFS 回退 index.html —— http.FileServer 对
		// /index.html 结尾的路径会 301 到 ./，形成重定向循环
		name := strings.TrimPrefix(c.Request.URL.Path, "/")
		if name == "" {
			name = "index.html"
		}
		data, err := fs.ReadFile(sub, name)
		if err != nil {
			data, _ = fs.ReadFile(sub, "index.html")
			name = "index.html"
		}
		ct := mime.TypeByExtension(filepath.Ext(name))
		if ct == "" {
			ct = http.DetectContentType(data)
		}
		c.Data(http.StatusOK, ct, data)
	})

	log.Printf("strm-tools %s 启动，端口 %s", version, cfg.Port)

	// 日志保留期清理（每日一次）
	logSvc := logger.New(db)
	go func() {
		ticker := time.NewTicker(24 * time.Hour)
		defer ticker.Stop()
		for range ticker.C {
			_ = logSvc.Cleanup(cfg.LogRetentionDays)
		}
	}()

	if err := r.Run(":" + cfg.Port); err != nil {
		log.Fatalf("服务启动失败: %v", err)
	}
}
