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
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ ./cmd/
COPY internal/ ./internal/
COPY web/dist ./web/dist
RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-s -w" -o /strm-tools ./cmd/server

# ---- 运行层 ----
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=go-build /strm-tools /strm-tools
EXPOSE 8080
VOLUME ["/config"]
ENTRYPOINT ["/strm-tools"]
