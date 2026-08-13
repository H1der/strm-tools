#!/bin/sh
# strm-tools entrypoint：自动修正挂载目录属主后降权执行（镜像以非 root 用户 uid 65532 运行）
set -e

CONFIG_DIR="${CONFIG_DIR:-/config}"

# 数据目录（SQLite 库 / cache / logs）：自动改为应用用户所有，免手动 chown
if [ -d "$CONFIG_DIR" ]; then
    chown -R 65532:65532 "$CONFIG_DIR"
fi

# 约定输出目录（README compose 示例挂载 /data；其他自定义输出路径需手动 chown 65532）
if [ -d /data ]; then
    chown -R 65532:65532 /data
fi

exec su-exec 65532:65532 /strm-tools "$@"
