package config

import (
	"bufio"
	"crypto/rand"
	"encoding/hex"
	"os"
	"strconv"
	"strings"
)

// Config 汇总运行时配置，来源：环境变量 + /config/app.env（环境变量优先）
type Config struct {
	ConfigDir        string // 数据卷目录（cache、logs）
	DBType           string // sqlite | postgres
	DSN              string // sqlite 文件路径或 PG DSN
	RedisAddr        string // 空 = 不启用 Redis
	RedisPassword    string // Redis 密码（仅在 RedisAddr 非空时使用）
	SecretKey        string // WebDAV 密码 AES 加密密钥
	Port             string // HTTP 端口
	LogRetentionDays int    // 日志保留天数
	Timezone         string // cron 时区
	SecurityCode     string // 忘记密码安全码
	Version          string // 构建版本
}

const DefaultSecurityCode = "alist-strm"

// Load 加载配置；SECRET_KEY 为空时生成随机临时密钥（重启后密文不可解，需持久化）。
func Load() *Config {
	loadEnvFile()

	cfg := &Config{
		ConfigDir:        getenv("CONFIG_DIR", "/config"),
		DBType:           getenv("DB_TYPE", "sqlite"),
		DSN:              getenv("DSN", "config.db"), // 相对路径解析到 CONFIG_DIR 下；Docker 中即 /config/config.db
		RedisAddr:        getenv("REDIS_ADDR", ""),
		RedisPassword:    getenv("REDIS_PASSWORD", ""),
		SecretKey:        getenv("SECRET_KEY", ""),
		Port:             getenv("PORT", "8066"),
		LogRetentionDays: getenvInt("LOG_RETENTION_DAYS", 30),
		Timezone:         getenv("TIMEZONE", "Asia/Shanghai"),
		SecurityCode:     getenv("SECURITY_CODE", DefaultSecurityCode),
	}
	if cfg.SecretKey == "" {
		buf := make([]byte, 32)
		_, _ = rand.Read(buf)
		cfg.SecretKey = hex.EncodeToString(buf)
	}
	return cfg
}

// loadEnvFile 读取 /config/app.env 中的 KEY=VALUE 行（不覆盖已存在的环境变量）
func loadEnvFile() {
	path := getenv("CONFIG_DIR", "/config") + "/app.env"
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		idx := strings.Index(line, "=")
		if idx <= 0 {
			continue
		}
		key := strings.TrimSpace(line[:idx])
		val := strings.TrimSpace(line[idx+1:])
		if _, ok := os.LookupEnv(key); !ok && key != "" {
			_ = os.Setenv(key, val)
		}
	}
}

func getenv(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func getenvInt(key string, def int) int {
	v := os.Getenv(key)
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return def
	}
	return n
}
