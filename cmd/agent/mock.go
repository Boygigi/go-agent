package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"

	"go-agent/internal/llm"
)

// startMockLLM 启动一个假的 LLM 服务，用于在没有 API Key 时体验整个 loop。
//
// 它的行为是硬编码的：收到含 "计算" / 数字的输入就调 calculator，
// 拿到结果后给出最终回答。目的是让你看清 loop 的时序，不是让你用。
//
// ★ 读这个函数时请对照你的真实输入，观察 messages 是怎么长的。★
func startMockLLM() *httptest.Server {
	var mu sync.Mutex
	var calls int32

	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req llm.ChatRequest
		json.NewDecoder(r.Body).Decode(&req)

		mu.Lock()
		n := atomic.AddInt32(&calls, 1)
		mu.Unlock()

		// 找到最后一条 user 消息，判断该不该调工具
		var lastUser string
		for i := len(req.Messages) - 1; i >= 0; i-- {
			if req.Messages[i].Role == llm.RoleUser {
				lastUser = req.Messages[i].Content
				break
			}
		}

		// 最后一条是 tool => 说明工具已经执行完，该收敛了
		last := req.Messages[len(req.Messages)-1]
		if last.Role == llm.RoleTool {
			resp := llm.ChatResponse{
				Usage: llm.Usage{PromptTokens: 400, CompletionTokens: 12, TotalTokens: 412},
				Choices: []llm.Choice{{
					FinishReason: "stop",
					Message: llm.Message{
						Role:    llm.RoleAssistant,
						Content: fmt.Sprintf("（mock 模式）工具返回了：%s。真实模型在这里会组织成自然语言。", last.Content),
					},
				}},
			}
			writeJSON(w, resp)
			return
		}

		// 判断是否该发起工具调用
		if expr := guessExpression(lastUser); expr != "" {
			resp := llm.ChatResponse{
				Usage: llm.Usage{PromptTokens: 120, CompletionTokens: 30, TotalTokens: 150},
				Choices: []llm.Choice{{
					FinishReason: llm.FinishReasonToolCalls,
					Message: llm.Message{
						Role: llm.RoleAssistant,
						ToolCalls: []llm.ToolCall{{
							ID:   fmt.Sprintf("call_mock_%d", n),
							Type: "function",
							Function: llm.FunctionCall{
								Name:      "calculator",
								Arguments: fmt.Sprintf(`{"expression":%q}`, expr),
							},
						}},
					},
				}},
			}
			writeJSON(w, resp)
			return
		}

		// 不需要工具，直接回答
		resp := llm.ChatResponse{
			Usage: llm.Usage{PromptTokens: 100, CompletionTokens: 15, TotalTokens: 115},
			Choices: []llm.Choice{{
				FinishReason: "stop",
				Message: llm.Message{
					Role:    llm.RoleAssistant,
					Content: "（mock 模式）我不知道该怎么回答。接入真实模型后这里会有真正的回答。",
				},
			}},
		}
		writeJSON(w, resp)
	}))
}

// guessExpression 从中文输入里粗暴地抠出一个数学表达式。
// 只为了 mock 演示，真实模型靠语义理解。
func guessExpression(s string) string {
	var b strings.Builder
	for _, r := range s {
		if (r >= '0' && r <= '9') || r == '+' || r == '-' || r == '*' || r == '/' || r == '(' || r == ')' {
			b.WriteRune(r)
		}
	}
	got := b.String()
	if len(got) < 3 {
		return ""
	}
	// 至少要有一个运算符
	if !strings.ContainsAny(got, "+-*/") {
		return ""
	}
	// 去掉末尾悬空的运算符
	got = strings.TrimRight(got, "+-*/")
	return got
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}
