# strm-tools

用 Go (Gin) + Vue 重写的 alist-strm：遍历 alist 的目录生成 `.strm` 文件，支持可选下载、定时任务、STRM 校验。

相比原版 Python 版：**单二进制部署、无 Python 环境依赖、SQLite/PostgreSQL 双数据库**。

## 功能

- 📁 配置管理：alist 配置 CRUD（token 令牌认证）、复制、批量/单次运行
- 📄 STRM 生成：增量/全量模式、目录树缓存、大小阈值、格式过滤、并发遍历（worker 池 + 目录级限速防风控）
- 📋 STRM 复制：从 openlist/alist 复制已生成的 .strm 到本地输出目录（保持目录结构、大小相等跳过、可选同步删除本地多余 .strm 与空目录）
- ⬇️ 可选下载：字幕/图片/元数据文件下载队列（随机间隔、本地存在跳过）
- ⏰ 定时任务：内置调度器（robfig/cron），任务存 DB 重启不丢；STRM 生成 / 快速校验 / 慢速校验 / strm 复制四种模式
- ⚠️ STRM 校验：快扫（对照缓存树）/ 慢扫（逐链接请求验证）
- 📋 日志：DB 存储（攒批写入）、分页查询、保留期自动清理
- 🔧 工具：.strm 域名批量替换、版本检查
- 🔐 认证：JWT + bcrypt

## 快速开始（Docker）

### 方式一：使用 Docker Hub 镜像（推荐）

```bash
docker pull hider188/strm-tools:latest
```

`docker-compose.yml` 示例：

```yaml
services:
  app:
    image: hider188/strm-tools:latest
    container_name: strm-tools
    ports:
      - "8066:8066"
    volumes:
      - ./config:/config          # 数据（SQLite 库 / cache / logs）
      - /path/to/output:/data     # .strm 输出目录（任务「输出目录」填 /data/...）
    environment:
      - SECRET_KEY=请改成自己的长随机串  # 必须持久化，否则重启后密文无法解密
      - PUID=1024            # 宿主机用户 UID（`id -u <用户名>`），设为 NAS 用户可直读写其共享目录
      - PGID=100             # 宿主机用户 GID（`id -g <用户名>`）
      - PORT=8066
      - CONFIG_DIR=/config
    restart: unless-stopped
    healthcheck:
      test: ["CMD", "/strm-tools", "health"]
      interval: 30s
      timeout: 5s
      retries: 3
```

启动即可，无需手动 chown——入口脚本会自动把 `CONFIG_DIR` 与约定输出目录 `/data` 改为应用用户（uid 65532）所有。自定义输出路径（非 `/data` 挂载点）仍需 `chown 65532:65532`。

### 方式二：本地构建

```bash
docker compose up -d --build
# 打开 http://localhost:8066，首次访问注册账号
```

### 部署注意事项

- **PUID/PGID（推荐设置）**：应用默认以 uid 65532 运行，访问挂载的 NAS 共享目录会遇权限问题。把 `PUID`/`PGID` 设为宿主机用户的 ID（`id -u` / `id -g`），应用即以该用户身份运行，可读写其拥有的共享目录——这是 Sonarr/jellyfin 等媒体工具的通用做法
- **非 root 用户**：`CONFIG_DIR` 与 `/data` 挂载点由入口脚本自动 chown 到 PUID/PGID；其他挂载路径的访问权由 PUID/PGID 决定
- **输出目录是容器内路径**：任务表单的「输出目录」填的是容器内路径（如 `/my_netdisk/strm-output`），需先把宿主机目录挂载进容器（见上方 volumes）
- **SECRET_KEY**：生产必须设置并持久化，否则重启后已加密的令牌/密码无法解密
- **国内网络**：Dockerfile 已内置 `GOPROXY=https://goproxy.cn`；基础镜像均来自 Docker Hub（可配 registry mirror），不再依赖 gcr.io

## 环境变量

| 变量 | 默认 | 说明 |
|---|---|---|
| `CONFIG_DIR` | `/config` | 数据卷（cache、logs） |
| `DB_TYPE` | `sqlite` | `sqlite` / `postgres` |
| `DSN` | `config.db` | sqlite 相对路径（解析到 CONFIG_DIR）或 PostgreSQL DSN，如 `host=localhost user=x password=x dbname=x port=5432 sslmode=disable` |
| `SECRET_KEY` | 随机 | 配置令牌/密码加密密钥，**生产必须设置并持久化**（否则重启后密文无法解密） |
| `REDIS_ADDR` | 空 | 设置则启用 Redis 目录树缓存（替代文件缓存 `cache/webdav_directory_cache_*.json`；两者 JSON 结构一致可互读） |
| `REDIS_PASSWORD` | 空 | Redis 密码（仅在 `REDIS_ADDR` 非空时使用） |
| `PORT` | `8066` | HTTP 端口 |
| `SECURITY_CODE` | `alist-strm` | 忘记密码安全码 |
| `LOG_RETENTION_DAYS` | `30` | 日志保留天数（启动时清理一次，此后每 24 小时清理；≤0 关闭自动清理） |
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

## 目录树缓存

- 默认**文件缓存**：`{CONFIG_DIR}/cache/webdav_directory_cache_{task_id}.json`，无需任何配置
- 可选 **Redis 缓存**：设置 `REDIS_ADDR` 后启用（键 `strm_tools:cache:{task_id}`，无过期）。Redis 不可达时任务不受影响——读取失败自动走全量更新，写入失败仅记日志
- 两种缓存 JSON 结构一致，切换配置即可迁移；`REDIS_ADDR` 从空切到非空后旧文件缓存自然废弃（不清理）

### 生成与增量更新

生成任务按远程目录逐个检查本地文件。根目录和多层目录都按当前目录下的文件名匹配，已有同名 STRM 和附件会跳过，缺失文件可在下一轮补建。全量模式会重新列出远程目录。增量模式仅复用修改时间相同的叶子目录，依赖引擎在目录内容变化时更新修改时间。父目录仍会分页查询。目录请求失败时继续处理其他目录，并保留上次完整缓存。

目录并发默认 8，上限 64。每个 worker 独立执行请求间隔设置，附件下载按原间隔执行。内存占用随远程目录树、待处理目录数和各 worker 当前目录的文件数增长。文件缓存使用紧凑 JSON，兼容旧版缩进格式。

### 性能复测

在项目根目录用 Go 编译基准程序，使用 Python 3 采样进程资源。Windows 采样需要 psutil。下例在隔离的临时目录中实写 1 万个 STRM，使用本机模拟的分页 HTTP 服务、SQLite 和文件缓存。

```powershell
go test -c -o "$env:TEMP/strm-bench.exe" ./bench
python bench/measure.py "$env:TEMP/strm-bench.exe" result.jsonl --layout nested --videos 10000 --trials 5
```

Linux 可将可执行文件路径换成 `/tmp/strm-bench`。每轮依次测全量、无变化、增加 1% 视频（至少 1 个）。`--layout flat` 为根目录，`shallow` 为单层，`nested` 为多级，`paced` 为根目录一对一字幕且下载间隔固定 1 秒。可用 `--latency 25` 注入每次列表请求的延迟（毫秒）。输出按行追加，前后版本应使用不同的结果文件。取各阶段 `ms` 的中位数，配合 `sha256` 和文件数核对结果。记录的 CPU、RSS、读写量包含模拟服务，文件内容校验在计时外执行。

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
  util/              密码（bcrypt）、AES 加密
  alist/             alist 管理 API（token 认证：/api/me 验证、/api/fs/list 列目录与刷新）
web/                 Vue 3 + Element Plus 前端（构建产物 go:embed 嵌入）
```

## 致谢

- [alist-strm](https://github.com/tefuirZ/alist-strm) — 本项目的前身（原版 Python 项目），感谢其提供的思路与启发

## 许可证

[GNU Affero General Public License v3.0](LICENSE)（与 alist-strm 一致）
