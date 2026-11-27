package tools

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCalculator(t *testing.T) {
	calc := NewCalculator()
	cases := []struct {
		expr string
		want string
	}{
		{`{"expression":"2+3"}`, "5"},
		{`{"expression":"(3+5)*2"}`, "16"},
		{`{"expression":"10/4"}`, "2.5"},
		{`{"expression":"-3+1"}`, "-2"},
		{`{"expression":"2*(3+(4-1))"}`, "12"},
	}
	for _, c := range cases {
		got, err := calc.Execute(context.Background(), c.expr)
		if err != nil {
			t.Errorf("%s: unexpected error: %v", c.expr, err)
			continue
		}
		if got != c.want {
			t.Errorf("%s = %q, want %q", c.expr, got, c.want)
		}
	}
}

func TestCalculatorErrors(t *testing.T) {
	calc := NewCalculator()
	// 坏表达式必须返回错误，而不是 panic
	for _, bad := range []string{
		`{"expression":"1/0"}`,
		`{"expression":"2+"}`,
		`{"expression":"(1+2"}`,
		`{"expression":"abc"}`,
		`not json`,
	} {
		if _, err := calc.Execute(context.Background(), bad); err == nil {
			t.Errorf("%s: 期望返回错误，实际 nil", bad)
		}
	}
}

// TestReadFileSandbox 是安全边界的回归测试。
// ★ 你要养成习惯：任何接受用户/模型输入的路径操作，都要有这个测试。
func TestReadFileSandbox(t *testing.T) {
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, "ok.txt"), []byte("hello agent"), 0o644)

	rf := NewReadFile(root)

	// 正常读取
	got, err := rf.Execute(context.Background(), `{"path":"ok.txt"}`)
	if err != nil {
		t.Fatalf("正常读取失败: %v", err)
	}
	if got != "hello agent" {
		t.Errorf("内容 = %q", got)
	}

	// 越界必须拒绝
	for _, escape := range []string{
		`{"path":"../secret.txt"}`,
		`{"path":"..\\..\\windows\\win.ini"}`,
		`{"path":"C:\\Windows\\win.ini"}`,
	} {
		if _, err := rf.Execute(context.Background(), escape); err == nil {
			t.Errorf("%s: 越界访问没有被拒绝！这是严重安全问题", escape)
		}
	}
}

func TestRegistryUnknownTool(t *testing.T) {
	r := NewRegistry()
	r.Register(NewCalculator())
	_, err := r.Call(context.Background(), "nope", "{}")
	if err == nil || !strings.Contains(err.Error(), "unknown tool") {
		t.Errorf("期望 unknown tool 错误，得到 %v", err)
	}
}
