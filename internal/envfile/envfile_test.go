package envfile

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParseLine(t *testing.T) {
	cases := []struct {
		line  string
		key   string
		value string
		ok    bool
	}{
		{`KEY=value`, "KEY", "value", true},
		{`KEY = value `, "KEY", "value", true},
		{`KEY="value with spaces"`, "KEY", "value with spaces", true},
		{`KEY='single quoted'`, "KEY", "single quoted", true},
		{`export KEY=value`, "KEY", "value", true},
		{`# comment`, "", "", false},
		{``, "", "", false},
		{`   `, "", "", false},
		{`NOEQUALS`, "", "", false},
		{`=novalue`, "", "", false},
		{`KEY=`, "KEY", "", true}, // 空值合法
		{`KEY=a=b`, "KEY", "a=b", true},
		{`KEY=sk-abc123`, "KEY", "sk-abc123", true},
	}
	for _, c := range cases {
		key, value, ok := parseLine(c.line)
		if ok != c.ok || key != c.key || value != c.value {
			t.Errorf("parseLine(%q) = (%q,%q,%v), 期望 (%q,%q,%v)",
				c.line, key, value, ok, c.key, c.value, c.ok)
		}
	}
}

func TestLoad(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".env")
	content := `# 测试用
DEEPSEEK_API_KEY=sk-test123
export LLM_MODEL=deepseek-chat

QUOTED="hello world"
`
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	// 清理现场
	for _, k := range []string{"DEEPSEEK_API_KEY", "LLM_MODEL", "QUOTED", "EXISTING"} {
		t.Setenv(k, "")
		os.Unsetenv(k)
	}

	// 预置一个已存在的变量，验证不被覆盖
	os.Setenv("EXISTING", "keep-me")
	defer os.Unsetenv("EXISTING")

	if err := Load(path); err != nil {
		t.Fatalf("Load 失败: %v", err)
	}

	if got := os.Getenv("DEEPSEEK_API_KEY"); got != "sk-test123" {
		t.Errorf("DEEPSEEK_API_KEY = %q", got)
	}
	if got := os.Getenv("LLM_MODEL"); got != "deepseek-chat" {
		t.Errorf("LLM_MODEL = %q", got)
	}
	if got := os.Getenv("QUOTED"); got != "hello world" {
		t.Errorf("QUOTED = %q", got)
	}
	if got := os.Getenv("EXISTING"); got != "keep-me" {
		t.Errorf("已存在的变量被覆盖了: %q", got)
	}
}

// TestExistingEnvWins 验证：命令行设置的环境变量优先级高于 .env
func TestExistingEnvWins(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".env")
	os.WriteFile(path, []byte("MY_KEY=from-file\n"), 0o644)

	os.Setenv("MY_KEY", "from-shell")
	defer os.Unsetenv("MY_KEY")

	if err := Load(path); err != nil {
		t.Fatal(err)
	}
	if got := os.Getenv("MY_KEY"); got != "from-shell" {
		t.Errorf("MY_KEY = %q, 期望 from-shell（命令行应优先）", got)
	}
}

// TestBOM 验证带 UTF-8 BOM 的 .env 也能正确解析。
//
// 这不是假想问题：Windows 上 PowerShell 的 Set-Content -Encoding utf8
// 和记事本都会写 BOM，是新手踩坑最高频的一处。
func TestBOM(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".env")

	// 手动构造带 BOM 的内容
	content := "\ufeffBOM_KEY=works\nSECOND=ok\n"
	os.WriteFile(path, []byte(content), 0o644)

	os.Unsetenv("BOM_KEY")
	os.Unsetenv("SECOND")
	defer os.Unsetenv("BOM_KEY")
	defer os.Unsetenv("SECOND")

	if err := Load(path); err != nil {
		t.Fatalf("Load 失败: %v", err)
	}
	if got := os.Getenv("BOM_KEY"); got != "works" {
		t.Errorf("BOM_KEY = %q，期望 works（BOM 未被剥离）", got)
	}
	if got := os.Getenv("SECOND"); got != "ok" {
		t.Errorf("SECOND = %q", got)
	}
}

// TestMissingFileIsOK 验证：没有 .env 不算错误
func TestMissingFileIsOK(t *testing.T) {
	if err := Load(filepath.Join(t.TempDir(), "nope.env")); err != nil {
		t.Errorf("文件不存在应返回 nil，得到 %v", err)
	}
}
