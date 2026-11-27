package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ---------- 工具 1：计算器 ----------

// CalcArgs 是计算器入参。
type CalcArgs struct {
	Expression string `json:"expression"`
}

// NewCalculator 创建一个安全四则运算工具。
//
// 为什么用自己写的递归下降解析器，而不用 eval 或第三方库？
// 因为要让你看清："工具实现" 就是普通的后端代码，没有任何魔法。
// 换句话说——你已有的后端能力，直接就是 Agent 的能力。
func NewCalculator() Tool {
	return Tool{
		Name:        "calculator",
		Description: "计算一个数学表达式，支持 + - * / 和括号。用于任何需要精确数值计算的场合。",
		Parameters: json.RawMessage(`{
			"type": "object",
			"properties": {
				"expression": {
					"type": "string",
					"description": "数学表达式，例如 (3+5)*2"
				}
			},
			"required": ["expression"]
		}`),
		Execute: func(ctx context.Context, argsJSON string) (string, error) {
			var args CalcArgs
			if err := json.Unmarshal([]byte(argsJSON), &args); err != nil {
				return "", fmt.Errorf("参数解析失败，期望 {\"expression\": \"...\"}: %w", err)
			}
			if args.Expression == "" {
				return "", fmt.Errorf("expression 不能为空")
			}
			v, err := evalExpr(args.Expression)
			if err != nil {
				return "", err
			}
			// 整数值去掉小数点，读起来更干净
			if v == float64(int64(v)) {
				return fmt.Sprintf("%d", int64(v)), nil
			}
			return fmt.Sprintf("%g", v), nil
		},
	}
}

// ---------- 工具 2：HTTP 抓取 ----------

// FetchArgs 是抓取工具入参。
type FetchArgs struct {
	URL     string `json:"url"`
	MaxSize int    `json:"max_size"`
}

// NewHTTPFetch 创建网页抓取工具。
//
// 这是最典型的 Agent 工具：Agent 靠它获得"世界知识"。
// 注意：真实项目里这个工具需要 SSRF 防护、域名白名单、HTML 清洗。
func NewHTTPFetch() Tool {
	return Tool{
		Name:        "http_fetch",
		Description: "抓取一个网页并返回文本内容。用于获取实时信息、查阅文档。返回内容会被截断。",
		Parameters: json.RawMessage(`{
			"type": "object",
			"properties": {
				"url": {
					"type": "string",
					"description": "完整 URL，必须带 http:// 或 https://"
				},
				"max_size": {
					"type": "integer",
					"description": "最多返回多少字节，默认 4000"
				}
			},
			"required": ["url"]
		}`),
		Execute: func(ctx context.Context, argsJSON string) (string, error) {
			var args FetchArgs
			if err := json.Unmarshal([]byte(argsJSON), &args); err != nil {
				return "", fmt.Errorf("参数解析失败: %w", err)
			}
			u, err := url.Parse(args.URL)
			if err != nil {
				return "", fmt.Errorf("URL 非法: %w", err)
			}
			if u.Scheme != "http" && u.Scheme != "https" {
				return "", fmt.Errorf("只支持 http/https，收到 %q", u.Scheme)
			}
			if args.MaxSize <= 0 {
				args.MaxSize = 4000
			}
			if args.MaxSize > 20000 {
				args.MaxSize = 20000
			}

			reqCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
			defer cancel()

			req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, args.URL, nil)
			if err != nil {
				return "", err
			}
			req.Header.Set("User-Agent", "go-agent-learning/1.0")

			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				return "", fmt.Errorf("请求失败: %w", err)
			}
			defer resp.Body.Close()

			raw, err := io.ReadAll(io.LimitReader(resp.Body, int64(args.MaxSize)))
			if err != nil {
				return "", fmt.Errorf("读取失败: %w", err)
			}

			text := stripHTML(string(raw))
			return fmt.Sprintf("HTTP %d\n%s", resp.StatusCode, text), nil
		},
	}
}

// ---------- 工具 3：文件读取 ----------

// ReadFileArgs 是读文件入参。
type ReadFileArgs struct {
	Path string `json:"path"`
}

// NewReadFile 创建受限的文件读取工具。
//
// ★ 安全边界演示：工具的描述和实现都要限制作用域。
// 一个能读任意路径的工具 = 一个能泄露你 SSH 私钥的工具。
func NewReadFile(root string) Tool {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		panic(err)
	}
	return Tool{
		Name:        "read_file",
		Description: fmt.Sprintf("读取工作目录 %s 下的文本文件。只能读取该目录内的文件。", absRoot),
		Parameters: json.RawMessage(`{
			"type": "object",
			"properties": {
				"path": {
					"type": "string",
					"description": "相对于工作目录的文件路径"
				}
			},
			"required": ["path"]
		}`),
		Execute: func(ctx context.Context, argsJSON string) (string, error) {
			var args ReadFileArgs
			if err := json.Unmarshal([]byte(argsJSON), &args); err != nil {
				return "", fmt.Errorf("参数解析失败: %w", err)
			}
			full, err := resolveInside(absRoot, args.Path)
			if err != nil {
				return "", err
			}
			data, err := os.ReadFile(full)
			if err != nil {
				return "", fmt.Errorf("读取 %s 失败: %w", args.Path, err)
			}
			const limit = 8000
			if len(data) > limit {
				return string(data[:limit]) + "\n... (已截断)", nil
			}
			return string(data), nil
		},
	}
}

// resolveInside 把相对路径解析到 root 内部，拒绝越界。
func resolveInside(root, rel string) (string, error) {
	if rel == "" {
		return "", fmt.Errorf("path 不能为空")
	}
	if filepath.IsAbs(rel) {
		return "", fmt.Errorf("请使用相对路径，不要用绝对路径")
	}
	full := filepath.Join(root, rel)
	absFull, err := filepath.Abs(full)
	if err != nil {
		return "", err
	}
	relCheck, err := filepath.Rel(root, absFull)
	if err != nil {
		return "", err
	}
	if strings.HasPrefix(relCheck, "..") {
		return "", fmt.Errorf("路径越界：%s 不在允许的目录内", rel)
	}
	return absFull, nil
}

// stripHTML 是一个极简的 HTML 去标签器。
// 真实项目请用 goquery + readability。
func stripHTML(s string) string {
	var b strings.Builder
	inTag := false
	inScript := false
	lower := strings.ToLower(s)

	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case !inTag && c == '<':
			// 检测 script/style 块
			if i+7 < len(lower) && (lower[i:i+7] == "<script" || lower[i:i+6] == "<style") {
				inScript = true
			}
			inTag = true
		case inTag && c == '>':
			inTag = false
			if inScript {
				end := "</script"
				if i+8 < len(lower) && lower[i:i+8] == end {
					inScript = false
				}
			}
			b.WriteByte(' ')
		case inTag || inScript:
			// 丢弃
		default:
			b.WriteByte(c)
		}
	}

	out := b.String()
	out = strings.Join(strings.Fields(out), " ")
	return collapse(out)
}

func collapse(s string) string {
	out := make([]rune, 0, len(s))
	prevSpace := false
	for _, r := range s {
		if r == ' ' || r == '\t' || r == '\n' || r == '\r' {
			if prevSpace {
				continue
			}
			prevSpace = true
			out = append(out, ' ')
			continue
		}
		prevSpace = false
		out = append(out, r)
	}
	return strings.TrimSpace(string(out))
}
