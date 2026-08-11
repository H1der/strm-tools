package util

import "testing"

func TestVerifyPasswordFormats(t *testing.T) {
	// bcrypt（新版默认）
	bc, err := HashPassword("pass1234")
	if err != nil {
		t.Fatal(err)
	}
	if !VerifyPassword(bc, "pass1234") || VerifyPassword(bc, "wrong") {
		t.Error("bcrypt 校验异常")
	}

	// werkzeug pbkdf2（旧版 alist-strm <3.x 默认；3.x 起 hash 为 hex）
	pbk := "pbkdf2:sha256:1000000$4FNUOhy54whdPQNA$7062c6c1eea04d5e7eeeff36b4a496c7ab617354cccab5f9ea69d43fc896cbf4"
	if !VerifyPassword(pbk, "pass1234") || VerifyPassword(pbk, "wrong") {
		t.Error("werkzeug pbkdf2 校验异常")
	}

	// werkzeug scrypt（旧版 alist-strm 3.x+ 默认）
	sc := "scrypt:32768:8:1$GhjurySLhDRLPbzW$803c9ee6800841441f7e60d0659dd1ddb80f3f7f30d269c839b3f842d55006b3c1ec3cfabc148f008c231b9d4ff1c3d468bd35f960a38fd1ee239a6e6d33ca69"
	if !VerifyPassword(sc, "known-pass-123") || VerifyPassword(sc, "wrong") {
		t.Error("werkzeug scrypt 校验异常")
	}

	// 未知格式
	if VerifyPassword("unknown:format", "x") {
		t.Error("未知格式不应通过")
	}
}
