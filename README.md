# Go-agent：手写一个 Agent，而不是调用一个框架

一个**约 600 行、零框架依赖**的 Agent 学习项目。为有后端基础的 Go 工程师设计。

> 核心论点：Agent 没有魔法。剥掉所有框架，它就是
> **LLM + 工具 + 一个 while 循环 + 上下文管理**。
> 先亲手写一遍，你才能看穿任何框架在做什么。

---

## 立刻跑起来（无需 API Key）

```powershell
go run ./cmd/agent -mock -once "(3+5)*2 等于几？"
```

输出会打印出每一步的时序——这就是你以后要在所有 Agent 框架里找的东西：

```
*** MOCK 模式：不消耗真实 token，用于观察 loop 时序 ***
模型: mock-model @ http://127.0.0.1:...
工具: 3 个

[step 1] 模型请求 1 个工具调用
  -> calculator({"expression":"(3+5)*2"})
  <- 16
[step 2] 最终回答 (finish=stop)

=== 最终回答 ===
16
```

**两轮模型调用，一次工具执行。** 就这么简单。

---

## 接真实模型

```powershell
# DeepSeek（推荐，便宜且中文好）
$env:DEEPSEEK_API_KEY="sk-..."
go run ./cmd/agent

# 或 OpenAI
$env:OPENAI_API_KEY="sk-..."
go run ./cmd/agent

# 或任意 OpenAI 兼容服务（Moonshot / 本地 vLLM / Ollama）
$env:LLM_BASE_URL="http://localhost:8000/v1"
$env:LLM_API_KEY="dummy"
$env:LLM_MODEL="qwen2.5-7b-instruct"
go run ./cmd/agent
```

交互模式支持多轮对话（`messages` 会累积——这就是"记忆"的真相）。

---

## 代码地图（按阅读顺序）

| 文件 | 行数 | 为什么读它 |
|---|---|---|
| **`internal/agent/agent.go`** | ~200 | **★ 核心。整个 Agent 就是这一个 loop。** |
| `internal/llm/types.go` | ~110 | 协议的数据结构。重点看 `ToolCall` / `ToolCallID` |
| `internal/tools/registry.go` | ~110 | 工具注册与分发 |
| `internal/tools/builtin.go` | ~280 | 三个真实工具，含路径沙箱实现 |
| `internal/agent/agent_test.go` | ~230 | **★ 测试注释比代码更有信息量**，讲清了 messages 的时序 |
| `docs/learning-path.md` | - | **★ 四阶段学习路线 + 7 天计划** |

---

## 内置工具

| 工具 | 教给你什么 |
|---|---|
| `calculator` | 工具就是普通后端代码——你已有的能力直接变成 Agent 的能力 |
| `http_fetch` | Agent 如何获得实时信息；以及**提示注入从哪进来** |
| `read_file` | **安全边界**：路径沙箱、越界拒绝（有测试守护） |

---

## 五个必做的破坏性实验

跑通之后，**故意把代码改坏**，观察怎么坏。这是理解得最快的方式：

1. 删掉 `agent.go` 里 `a.messages = append(a.messages, assistantMsg)` → API 报 400
   → *明白 `tool_calls` 消息是协议契约，不是可选项*
2. 把 `ToolCallID` 置空 → API 报 400
   → *明白 tool 结果必须精确配对到发起调用*
3. 把 `MaxSteps` 改成 1 → 直接报"未收敛"
   → *明白刹车是必需品*
4. 工具改成 `return "", err`（而不是回灌 `"ERROR: "+err`）→ Agent 崩掉
   → *明白**错误是给模型的信息，不是给你的异常***
5. 把某个工具的 `description` 改成 `"计算"` → 模型开始乱调或不调
   → *明白**工具描述就是 prompt***

---

## 测试

```powershell
go test ./... -v
```

测试用 `httptest` 伪造 LLM 服务端，**完全离线**，能断言：

- 两轮调用的时序正确
- assistant 的 `tool_calls` 消息未丢失（最常见的 400 错误）
- 工具错误以 `ERROR:` 前缀回灌而非崩溃
- 最大步数刹车生效
- 文件工具拒绝 `../` 和绝对路径越界

---

## 已知的"故意不做"

这是学习项目，以下都留给你作为练习：

- ❌ 流式输出（SSE）
- ❌ 重试退避
- ❌ 滑动窗口 / 上下文压缩
- ❌ 并行工具调用
- ❌ 会话持久化
- ❌ 结构化输出约束

每一条都在 `docs/learning-path.md` 的对应阶段里，配了具体做法。

---

## 一句话

> **Agent = LLM + 工具 + 循环 + 上下文管理。**
> 前三样一周能学会，第四样是一辈子的事。
> 你的后端功底在第四样上是加分项——别浪费它去背框架 API。
