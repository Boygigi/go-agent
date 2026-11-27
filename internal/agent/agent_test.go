package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"go-agent/internal/llm"
	"go-agent/internal/tools"
)

// fakeLLM 模拟一个会先调用工具、再给最终答案的模型。
//
// ★ 这个测试是整个学习项目里信息密度最高的部分：★
// 它把 "Agent loop" 压缩成了一个可断言的时序：
//
//	turn 1: 模型说"我要调用 calculator(2+3)"
//	turn 2: 模型拿到 5，说"答案是 5"
//
// 你能直接看到 messages 数组是怎么一步步长出来的。
func fakeLLM(t *testing.T, wantCalcResult string) (*httptest.Server, *int32) {
	t.Helper()
	var calls int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&calls, 1)

		var req llm.ChatRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Errorf("decode request: %v", err)
			w.WriteHeader(500)
			return
		}

		// 校验：请求里必须带工具定义，否则模型不可能发起调用
		if len(req.Tools) == 0 {
			t.Error("请求里没有 tools，模型无法调用工具")
		}

		resp := llm.ChatResponse{Usage: llm.Usage{PromptTokens: 100, CompletionTokens: 20, TotalTokens: 120}}

		if n == 1 {
			// 第一轮：模型要求调用工具
			resp.Choices = []llm.Choice{{
				FinishReason: llm.FinishReasonToolCalls,
				Message: llm.Message{
					Role:    llm.RoleAssistant,
					Content: "",
					ToolCalls: []llm.ToolCall{{
						ID:   "call_abc123",
						Type: "function",
						Function: llm.FunctionCall{
							Name:      "calculator",
							Arguments: `{"expression":"2+3"}`,
						},
					}},
				},
			}}
		} else {
			// 第二轮：必须能看到上一轮的工具结果
			last := req.Messages[len(req.Messages)-1]
			if last.Role != llm.RoleTool {
				t.Errorf("第 2 轮最后一条消息 role=%q，期望 tool", last.Role)
			}
			if last.ToolCallID != "call_abc123" {
				t.Errorf("tool_call_id=%q，期望 call_abc123 —— 这个字段错了 API 会 400", last.ToolCallID)
			}
			if !strings.Contains(last.Content, wantCalcResult) {
				t.Errorf("工具结果 %q 不含期望值 %q", last.Content, wantCalcResult)
			}

			// 还要校验：assistant 的 tool_calls 消息仍然在历史里
			foundAssistantToolCall := false
			for _, m := range req.Messages {
				if m.Role == llm.RoleAssistant && len(m.ToolCalls) > 0 {
					foundAssistantToolCall = true
				}
			}
			if !foundAssistantToolCall {
				t.Error("历史里丢失了 assistant 的 tool_calls 消息 —— 这是最常见的 400 错误来源")
			}

			resp.Choices = []llm.Choice{{
				FinishReason: "stop",
				Message: llm.Message{
					Role:    llm.RoleAssistant,
					Content: "答案是 " + wantCalcResult,
				},
			}}
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(resp)
	}))

	return srv, &calls
}

// TestAgentLoop 验证完整的一轮 "思考 -> 调工具 -> 再思考 -> 回答"。
func TestAgentLoop(t *testing.T) {
	srv, calls := fakeLLM(t, "5")
	defer srv.Close()

	client := llm.New(srv.URL, "fake-key", "fake-model")
	registry := tools.NewRegistry()
	registry.Register(tools.NewCalculator())

	a := New(Config{SystemPrompt: "test", MaxSteps: 5}, client, registry)

	answer, err := a.Run(context.Background(), "2+3 等于几？")
	if err != nil {
		t.Fatalf("Run 失败: %v", err)
	}
	if !strings.Contains(answer, "5") {
		t.Errorf("回答 = %q，期望包含 5", answer)
	}

	if got := *calls; got != 2 {
		t.Errorf("模型被调用 %d 次，期望 2 次（一轮工具 + 一轮收尾）", got)
	}

	// messages 应该长这样：
	//   [0] system
	//   [1] user
	//   [2] assistant (with tool_calls)
	//   [3] tool   (result)
	//   [4] assistant (final answer)
	msgs := a.Messages()
	if len(msgs) != 5 {
		t.Fatalf("历史长度 = %d，期望 5", len(msgs))
	}
	wantRoles := []llm.Role{llm.RoleSystem, llm.RoleUser, llm.RoleAssistant, llm.RoleTool, llm.RoleAssistant}
	for i, want := range wantRoles {
		if msgs[i].Role != want {
			t.Errorf("messages[%d].Role = %q，期望 %q", i, msgs[i].Role, want)
		}
	}

	// token 累加正确
	if u := a.Usage(); u.TotalTokens != 240 || u.PromptTokens != 200 {
		t.Errorf("usage = %+v，期望 prompt=200 total=240", u)
	}
}

// TestToolErrorIsFedBack 验证：工具报错时，错误文本会作为 tool 结果回灌，
// 而不是让整个 Agent 崩掉。这是 Agent 健壮性的核心机制。
func TestToolErrorIsFedBack(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&calls, 1)
		var req llm.ChatRequest
		json.NewDecoder(r.Body).Decode(&req)

		resp := llm.ChatResponse{}
		if n == 1 {
			// 故意调用不存在的工具
			resp.Choices = []llm.Choice{{
				FinishReason: llm.FinishReasonToolCalls,
				Message: llm.Message{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{{
					ID:       "c1",
					Type:     "function",
					Function: llm.FunctionCall{Name: "no_such_tool", Arguments: `{}`},
				}}},
			}}
		} else {
			last := req.Messages[len(req.Messages)-1]
			if !strings.HasPrefix(last.Content, "ERROR:") {
				t.Errorf("工具错误没有以 ERROR: 前缀回灌，收到 %q", last.Content)
			}
			if !strings.Contains(last.Content, "no_such_tool") {
				t.Errorf("错误信息里缺少工具名，模型无法自查")
			}
			resp.Choices = []llm.Choice{{
				FinishReason: "stop",
				Message:      llm.Message{Role: llm.RoleAssistant, Content: "工具不存在，我换个方式回答。"},
			}}
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(resp)
	}))
	defer srv.Close()

	registry := tools.NewRegistry()
	registry.Register(tools.NewCalculator())

	a := New(Config{MaxSteps: 5}, llm.New(srv.URL, "k", "m"), registry)
	answer, err := a.Run(context.Background(), "试试")
	if err != nil {
		t.Fatalf("工具报错不该中断循环: %v", err)
	}
	if answer == "" {
		t.Error("应该拿到最终回答")
	}
}

// TestMaxStepsBrake 验证刹车有效：模型无限要求调工具时会终止。
func TestMaxStepsBrake(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		resp := llm.ChatResponse{Choices: []llm.Choice{{
			FinishReason: llm.FinishReasonToolCalls,
			Message: llm.Message{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{{
				ID:       fmt.Sprintf("c%d", calls),
				Type:     "function",
				Function: llm.FunctionCall{Name: "calculator", Arguments: `{"expression":"1+1"}`},
			}}},
		}}}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(resp)
	}))
	defer srv.Close()

	registry := tools.NewRegistry()
	registry.Register(tools.NewCalculator())

	a := New(Config{MaxSteps: 3}, llm.New(srv.URL, "k", "m"), registry)
	_, err := a.Run(context.Background(), "死循环")
	if err == nil {
		t.Fatal("期望触发最大步数错误，但返回了 nil")
	}
	if !strings.Contains(err.Error(), "最大步数") {
		t.Errorf("错误信息不明确: %v", err)
	}
	if got := *&calls; got != 3 {
		t.Errorf("模型被调用 %d 次，期望恰好 3 次", got)
	}
}
