// Package tools 是工具注册表。
//
// Agent 的能力上限 = 你能给它多好的工具 + 多清楚的工具描述。
// 这个认知比任何框架都重要。
package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"sync"

	"go-agent/internal/llm"
)

// Tool 是一个可被模型调用的工具。
//
// 注意 Execute 的签名：入参是模型给的 JSON 字符串，出参是给模型看的文本。
// 为什么不用强类型反射？因为这里是学习项目，显式解析让你看清
// "模型输出的字符串 -> 你的 Go 结构体" 这一步有多脆弱。
type Tool struct {
	Name        string
	Description string
	// Parameters 是 JSON Schema，描述参数结构。
	Parameters json.RawMessage
	// Execute 执行工具。返回的字符串会作为 role=tool 消息回灌给模型。
	Execute func(ctx context.Context, argsJSON string) (string, error)
}

// Registry 是线程安全的工具集合。
type Registry struct {
	mu    sync.RWMutex
	tools map[string]Tool
}

// NewRegistry 创建注册表。
func NewRegistry() *Registry {
	return &Registry{tools: make(map[string]Tool)}
}

// Register 注册一个工具。
func (r *Registry) Register(t Tool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if t.Name == "" {
		panic("tool name is required")
	}
	if _, dup := r.tools[t.Name]; dup {
		panic("duplicate tool: " + t.Name)
	}
	r.tools[t.Name] = t
}

// Schemas 返回给模型看的工具定义列表（顺序稳定，便于观察缓存命中）。
func (r *Registry) Schemas() []llm.Tool {
	r.mu.RLock()
	defer r.mu.RUnlock()

	names := make([]string, 0, len(r.tools))
	for name := range r.tools {
		names = append(names, name)
	}
	sort.Strings(names)

	out := make([]llm.Tool, 0, len(names))
	for _, name := range names {
		t := r.tools[name]
		out = append(out, llm.Tool{
			Type: "function",
			Function: llm.ToolSchema{
				Name:        t.Name,
				Description: t.Description,
				Parameters:  t.Parameters,
			},
		})
	}
	return out
}

// Call 按名字执行工具。
//
// 关键设计：工具失败时返回的是 error，但调用方必须把错误文本也回灌给模型。
// 模型看不到你的 error，它只能看到字符串。这是 Agent 健壮性的核心。
func (r *Registry) Call(ctx context.Context, name, argsJSON string) (string, error) {
	r.mu.RLock()
	t, ok := r.tools[name]
	r.mu.RUnlock()

	if !ok {
		return "", fmt.Errorf("unknown tool: %s", name)
	}
	if argsJSON == "" {
		argsJSON = "{}"
	}
	return t.Execute(ctx, argsJSON)
}
