# strm-tools

用 Go (Gin) + Vue 重写的 alist-strm：遍历 alist 的目录生成 `.strm` 文件，支持可选下载、定时任务、STRM 校验。

相比原版 Python 版：**单二进制部署、内存占用 ~20-50MB（原版 ~150-250MB）、无 Python 环境依赖、SQLite/PostgreSQL 双数据库**。

## 功能

- 📁 配置管理：alist 配置 CRUD（token 令牌认证）、复制、批量/单次运行
- 📄 STRM 生成：增量/全量模式、目录树缓存、大小阈值、格式过滤、遍历随机停顿防风控
- ⬇️ 可选下载：字幕/图片/元数据文件下载队列（随机间隔、本地存在跳过）
- ⏰ 定时任务：内置调度器（robfig/cron），任务存 DB 重启不丢；STRM 生成 / 快速校验 / 慢速校验三种模式
- ⚠️ STRM 校验：快扫（对照缓存树）/ 慢扫（逐链接请求验证）
- 📋 日志：DB 存储、分页查询、保留期自动清理
- 🔧 工具：.strm 域名批量替换、版本检查
- 🔐 认证：JWT + bcrypt

## 快速开始（Docker）

```bash
docker compose up -d --build
# 打开 http://localhost:8066，首次访问注册账号
```

## 环境变量

| 变量 | 默认 | 说明 |
|---|---|---|
| `CONFIG_DIR` | `/config` | 数据卷（cache、logs） |
| `DB_TYPE` | `sqlite` | `sqlite` / `postgres` |
| `DSN` | `config.db` | sqlite 相对路径（解析到 CONFIG_DIR）或 PostgreSQL DSN，如 `host=localhost user=x password=x dbname=x port=5432 sslmode=disable` |
| `SECRET_KEY` | 随机 | 配置令牌/密码加密密钥，**生产必须设置并持久化**（否则重启后密文无法解密） |
| `REDIS_ADDR` | 空 | 设置则启用 Redis 缓存（目录树缓存） |
| `PORT` | `8066` | HTTP 端口 |
| `SECURITY_CODE` | `alist-strm` | 忘记密码安全码 |
| `LOG_RETENTION_DAYS` | `30` | 日志保留天数 |
| `TIMEZONE` | `Asia/Shanghai` | 定时任务时区 |

## 本地开发

```bash
# 后端
go run ./cmd/server
# 前端（热更新，代理到 :8066）
cd web && npm install && npm run dev
```

## 数据库选择

- **SQLite**：单文件、零配置，默认即可
- **PostgreSQL**：`DB_TYPE=postgres` + DSN，多实例/集中管理场景

## 项目结构

```
cmd/server/          入口（HTTP + health 子命令）
internal/
  api/               Gin 路由与处理器
  auth/              JWT
  config/            环境变量加载
  database/          GORM 初始化（SQLite/PostgreSQL 双驱动）
  models/            数据模型
  services/
    runner/          配置运行编排（遍历/STRM/下载）
    strm/            遍历、STRM 生成、缓存
    download/        下载队列
    validator/       STRM 校验（quick/slow）
    scheduler/       内置定时调度
    migrate/         存量数据迁移（启动时幂等执行）
    logger/          日志服务
  util/              密码（bcrypt/pbkdf2/scrypt）、AES 加密
  alist/             alist 管理 API（token 认证：/api/me 验证、/api/fs/list 列目录与刷新）
web/                 Vue 3 + Element Plus 前端（构建产物 go:embed 嵌入）
```

## 致谢

- [alist-strm](https://github.com/tefuirZ/alist-strm) — 本项目的前身（原版 Python 项目），感谢其提供的思路与启发
