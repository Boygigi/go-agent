// Package agent 实现 Agent 主循环。
//
// ★ 这个文件是整个项目的核心，只有 200 行左右。★
//
// 如果你只能读一个文件，就读这个。所有 Agent 框架
// （LangChain、AutoGPT、Claude Code、Cursor）剥掉包装后都是这个东西。
package agent

import (
	"context"
	"fmt"
	"strings"

	"go-agent/internal/llm"
	"go-agent/internal/tools"
)

// Config 是 Agent 的配置。
type Config struct {
	// SystemPrompt 决定 Agent 的人格和行为边界。这是"提示词工程"真正的战场。
	SystemPrompt string
	// MaxSteps 是硬性刹车。防止模型死循环烧钱。
	MaxSteps int
	// Verbose 打印每一步的思考过程，学习时务必打开。
	Verbose bool
}

// Agent 是一次对话的持有者。
//
// Messages 是它的全部状态——Agent 的"记忆"就是这个不断增长的数组。
// 没有任何隐藏状态，这就是全部。
type Agent struct {
	cfg      Config
	client   *llm.Client
	registry *tools.Registry
	messages []llm.Message
	usage    llm.Usage
}

// New 创建一个 Agent。
func New(cfg Config, client *llm.Client, registry *tools.Registry) *Agent {
	if cfg.MaxSteps <= 0 {
		cfg.MaxSteps = 15
	}
	a := &Agent{
		cfg:      cfg,
		client:   client,
		registry: registry,
	}
	if cfg.SystemPrompt != "" {
		a.messages = append(a.messages, llm.Message{
			Role:    llm.RoleSystem,
			Content: cfg.SystemPrompt,
		})
	}
	return a
}

// Usage 返回累计 token 用量。
func (a *Agent) Usage() llm.Usage { return a.usage }

// Messages 返回当前对话历史（只读用途，比如做持久化）。
func (a *Agent) Messages() []llm.Message { return a.messages }

// Run 处理一条用户输入，返回最终回答。
//
// ============ 这就是 Agent Loop ============
//
// 伪代码只有 5 行：
//
//	for step := 0; step < MaxSteps; step++ {
//	    resp := LLM(messages)
//	    if 没有工具调用 { return 文本回答 }
//	    for 每个工具调用 { 执行; 把结果 append 进 messages }
//	}
//
// 剩下的全是工程细节：错误处理、日志、刹车。
// ==========================================
func (a *Agent) Run(ctx context.Context, userInput string) (string, error) {
	a.messages = append(a.messages, llm.Message{
		Role:    llm.RoleUser,
		Content: userInput,
	})

	for step := 0; step < a.cfg.MaxSteps; step++ {
		// ---- 1. 问模型下一步做什么 ----
		resp, err := a.client.Chat(ctx, llm.ChatRequest{
			Messages: a.messages,
			Tools:    a.registry.Schemas(),
		})
		if err != nil {
			return "", fmt.Errorf("step %d: chat: %w", step+1, err)
		}

		a.usage.PromptTokens += resp.Usage.PromptTokens
		a.usage.CompletionTokens += resp.Usage.CompletionTokens
		a.usage.TotalTokens += resp.Usage.TotalTokens

		choice := resp.Choices[0]
		assistantMsg := choice.Message
		assistantMsg.Role = llm.RoleAssistant

		// ★ 必须把 assistant 消息原样存回历史。
		// 包括它的 ToolCalls——否则下一步模型看到 tool 结果却找不到
		// 是谁发起的调用，API 会直接报错。
		a.messages = append(a.messages, assistantMsg)

		// ---- 2. 没有工具调用 => 这就是最终答案，结束 ----
		if len(assistantMsg.ToolCalls) == 0 {
			if a.cfg.Verbose {
				fmt.Printf("[step %d] 最终回答 (finish=%s)\n", step+1, choice.FinishReason)
			}
			return assistantMsg.Content, nil
		}

		// ---- 3. 有工具调用 => 逐个执行，结果回灌 ----
		if a.cfg.Verbose {
			fmt.Printf("[step %d] 模型请求 %d 个工具调用\n", step+1, len(assistantMsg.ToolCalls))
		}

		for _, call := range assistantMsg.ToolCalls {
			if a.cfg.Verbose {
				fmt.Printf("  -> %s(%s)\n", call.Function.Name, oneLine(call.Function.Arguments, 160))
			}

			result, execErr := a.registry.Call(ctx, call.Function.Name, call.Function.Arguments)
			// ★ 核心认知：工具报错不是终止，而是"信息"。
			// 把错误当成文本喂回去，模型通常能自己纠正参数重试。
			if execErr != nil {
				result = "ERROR: " + execErr.Error()
			}

			if a.cfg.Verbose {
				fmt.Printf("  <- %s\n", oneLine(result, 200))
			}

			a.messages = append(a.messages, llm.Message{
				Role:       llm.RoleTool,
				Content:    result,
				ToolCallID: call.ID,
				Name:       call.Function.Name,
			})
		}
		// 循环继续：带着工具结果再去问模型。
	}

	return "", fmt.Errorf("达到最大步数 %d，Agent 未能收敛（可能陷入循环）", a.cfg.MaxSteps)
}

func oneLine(s string, n int) string {
	s = strings.ReplaceAll(s, "\n", "\\n")
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}
