// Package llm 是最小化的 LLM 客户端。
//
// 设计原则：只实现 Chat Completions 协议里 Agent 真正需要的那几个字段，
// 让你能一眼看完所有类型的定义，不被 SDK 的抽象层挡住。
// 兼容任何 OpenAI 协议的服务：OpenAI / DeepSeek / Moonshot / 本地 vLLM、Ollama。
package llm

import "encoding/json"

// Role 是消息角色。
type Role string

const (
	RoleSystem    Role = "system"
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
	RoleTool      Role = "tool"
)

// Message 是对话中的一条消息。
//
// 注意 ToolCalls 和 ToolCallID 这两个字段——它们是 Agent 的命脉：
//   - assistant 消息带 ToolCalls  => 模型想调用工具
//   - role=tool 的消息带 ToolCallID => 工具的执行结果，回灌给模型
type Message struct {
	Role       Role       `json:"role"`
	Content    string     `json:"content"`
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
	// Name 用于 role=tool 时标明是哪个工具返回的（部分服务商需要）
	Name string `json:"name,omitempty"`
}

// ToolCall 是模型请求的一次工具调用。
type ToolCall struct {
	ID       string       `json:"id"`
	Type     string       `json:"type"` // 恒为 "function"
	Function FunctionCall `json:"function"`
}

// FunctionCall 是具体的函数名和参数。
// Arguments 是 JSON 字符串，不是对象——这是协议里最容易踩坑的地方。
type FunctionCall struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

// Tool 是暴露给模型的工具定义。
type Tool struct {
	Type     string     `json:"type"` // 恒为 "function"
	Function ToolSchema `json:"function"`
}

// ToolSchema 描述一个工具。
// Parameters 用 JSON Schema 表达，模型靠它决定怎么填参数。
type ToolSchema struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Parameters  json.RawMessage `json:"parameters"`
}

// ChatRequest 是请求体。只列出 Agent 场景必须的字段。
type ChatRequest struct {
	Model       string    `json:"model"`
	Messages    []Message `json:"messages"`
	Tools       []Tool    `json:"tools,omitempty"`
	Temperature float64   `json:"temperature,omitempty"`
	MaxTokens   int       `json:"max_tokens,omitempty"`
}

// ChatResponse 是响应体（只取需要的字段）。
type ChatResponse struct {
	Choices []Choice  `json:"choices"`
	Usage   Usage     `json:"usage"`
	Error   *APIError `json:"error,omitempty"`
}

// Choice 是一次生成结果。
type Choice struct {
	Message      Message `json:"message"`
	FinishReason string  `json:"finish_reason"`
}

// Usage 是 token 用量。成本控制的关键。
type Usage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	TotalTokens      int `json:"total_tokens"`
}

// APIError 是服务端返回的错误。
type APIError struct {
	Message string `json:"message"`
	Type    string `json:"type"`
}

// FinishReasonToolCalls 表示模型因要调用工具而停止，不是最终回答。
const FinishReasonToolCalls = "tool_calls"
