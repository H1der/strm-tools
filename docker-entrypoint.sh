#!/bin/sh
# strm-tools entrypoint：
#   1. 按 PUID/PGID 修正 /config 与 /data 属主（默认 65532:65532）
#   2. 降权到 PUID:PGID 执行应用
# PUID/PGID 设为宿主机用户（如 NAS 管理员）时，应用可直接读写该用户拥有的挂载共享目录，
# 无需手动 chown。查宿主用户 ID：id -u <用户名> / id -g <用户名>
set -e

PUID="${PUID:-65532}"
PGID="${PGID:-65532}"

CONFIG_DIR="${CONFIG_DIR:-/config}"

if [ -d "$CONFIG_DIR" ]; then
    chown -R "$PUID:$PGID" "$CONFIG_DIR"
fi

# 约定输出目录（README compose 示例挂载 /data）；其他挂载点由 PUID/PGID 保证可访问
if [ -d /data ]; then
    chown -R "$PUID:$PGID" /data
fi

exec su-exec "$PUID:$PGID" /strm-tools "$@"
