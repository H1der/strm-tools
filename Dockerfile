# ---- 构建前端 ----
FROM node:20-alpine AS web-build
WORKDIR /web
COPY web/package.json web/package-lock.json* ./
RUN npm install
COPY web/ ./
RUN npm run build

# ---- 构建 Go 二进制 ----
FROM golang:1.26-alpine AS go-build
WORKDIR /build
# proxy.golang.org 在国内不可达，使用七牛 Go 模块镜像
ENV GOPROXY=https://goproxy.cn,direct
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ ./cmd/
COPY internal/ ./internal/
# 前端产物由 web-build 阶段产出（vite outDir 指向 cmd/server/webdist），
# 该目录在 .dockerignore 中排除，不能从构建上下文复制
COPY --from=web-build /cmd/server/webdist ./cmd/server/webdist
RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-s -w" -o /strm-tools ./cmd/server

# ---- 运行层 ----
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=go-build /strm-tools /strm-tools
EXPOSE 6000
VOLUME ["/config"]
ENTRYPOINT ["/strm-tools"]
