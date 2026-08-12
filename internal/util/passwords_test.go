package util

import "testing"

func TestVerifyPasswordFormats(t *testing.T) {
	// bcrypt（默认算法）
	bc, err := HashPassword("pass1234")
	if err != nil {
		t.Fatal(err)
	}
	if !VerifyPassword(bc, "pass1234") || VerifyPassword(bc, "wrong") {
		t.Error("bcrypt 校验异常")
	}

	// 未知格式
	if VerifyPassword("unknown:format", "x") {
		t.Error("未知格式不应通过")
	}
}
