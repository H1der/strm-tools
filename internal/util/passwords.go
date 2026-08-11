package util

import (
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"hash"
	"strconv"
	"strings"

	"golang.org/x/crypto/bcrypt"
	"golang.org/x/crypto/pbkdf2"
	"golang.org/x/crypto/scrypt"
)

// HashPassword 生成 bcrypt 哈希（新版默认算法）
func HashPassword(password string) (string, error) {
	b, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	return string(b), err
}

// VerifyPassword 校验密码：bcrypt 或旧版 werkzeug（pbkdf2/scrypt）格式均支持
func VerifyPassword(storedHash, password string) bool {
	switch {
	case strings.HasPrefix(storedHash, "$2"):
		return bcrypt.CompareHashAndPassword([]byte(storedHash), []byte(password)) == nil
	case strings.HasPrefix(storedHash, "pbkdf2:"):
		ok, err := verifyWerkzeugPBKDF2(storedHash, password)
		return err == nil && ok
	case strings.HasPrefix(storedHash, "scrypt:"):
		ok, err := verifyWerkzeugScrypt(storedHash, password)
		return err == nil && ok
	}
	return false
}

// verifyWerkzeugPBKDF2 兼容 werkzeug 的
// "pbkdf2:sha256:<iterations>$<salt>$<hash>" 格式。
// werkzeug 2.x 与 3.x 编码不同（salt/hash 可能 base64 也可能 hex/原文），
// 逐个候选尝试，任一匹配即通过。
func verifyWerkzeugPBKDF2(storedHash, password string) (bool, error) {
	parts := strings.Split(storedHash, "$")
	if len(parts) != 3 {
		return false, nil
	}
	meta := strings.Split(parts[0], ":")
	if len(meta) != 3 || meta[0] != "pbkdf2" {
		return false, nil
	}
	iterations, err := strconv.Atoi(meta[2])
	if err != nil || iterations <= 0 {
		return false, nil
	}

	var h func() hash.Hash
	switch meta[1] {
	case "sha256":
		h = sha256.New
	case "sha512":
		h = sha512.New
	case "sha1":
		h = sha1.New
	default:
		return false, nil
	}

	// salt 候选：base64 解码 / 原文字节
	saltCandidates := [][]byte{}
	if b, err := base64.StdEncoding.DecodeString(parts[1]); err == nil {
		saltCandidates = append(saltCandidates, b)
	}
	saltCandidates = append(saltCandidates, []byte(parts[1]))

	// hash 候选：hex / base64
	hashCandidates := [][]byte{}
	if b, err := hex.DecodeString(parts[2]); err == nil {
		hashCandidates = append(hashCandidates, b)
	}
	if b, err := base64.StdEncoding.DecodeString(parts[2]); err == nil {
		hashCandidates = append(hashCandidates, b)
	}

	for _, salt := range saltCandidates {
		for _, expected := range hashCandidates {
			derived := pbkdf2.Key([]byte(password), salt, iterations, len(expected), h)
			if subtle.ConstantTimeCompare(derived, expected) == 1 {
				return true, nil
			}
		}
	}
	return false, nil
}

// verifyWerkzeugScrypt 兼容 werkzeug 3.x 的
// "scrypt:<N>:<r>:<p>$<salt>$<hash>" 格式。
// 注意：salt 字段是 gen_salt 生成的 base64 字符串（scrypt 直接以其 ASCII
// 字节作 salt）；hash 字段是派生密钥的 hex；个别版本 hash 为 base64，需兼容。
func verifyWerkzeugScrypt(storedHash, password string) (bool, error) {
	meta := strings.SplitN(storedHash, "$", 3)
	if len(meta) != 3 {
		return false, nil
	}
	params := strings.Split(strings.TrimPrefix(meta[0], "scrypt:"), ":")
	if len(params) != 3 {
		return false, nil
	}
	n, err1 := strconv.Atoi(params[0])
	r, err2 := strconv.Atoi(params[1])
	p, err3 := strconv.Atoi(params[2])
	if err1 != nil || err2 != nil || err3 != nil || n <= 0 || r <= 0 || p <= 0 {
		return false, nil
	}

	// salt = base64 字符串的 ASCII 字节（werkzeug 语义）
	salt := []byte(meta[1])

	// hash 字段：优先 hex，兜底 base64
	var expected []byte
	if h, err := hex.DecodeString(meta[2]); err == nil {
		expected = h
	} else if b, err := base64.StdEncoding.DecodeString(meta[2]); err == nil {
		expected = b
	} else {
		return false, nil
	}

	derived, err := scrypt.Key([]byte(password), salt, n, r, p, len(expected))
	if err != nil {
		return false, nil
	}
	return subtle.ConstantTimeCompare(derived, expected) == 1, nil
}
