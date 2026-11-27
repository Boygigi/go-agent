# 使用指南

完整的使用说明。如果你刚接触这个项目，先看 [README](../README.md)。

---

## 目录

- [环境要求](#环境要求)
- [安装与运行](#安装与运行)
- [配置模型](#配置模型)
- [命令行参数](#命令行参数)
- [代码地图](#代码地图)
- [内置工具](#内置工具)
- [五个必做的破坏性实验](#五个必做的破坏性实验)
- [测试](#测试)
- [常见问题](#常见问题)
- [已知的"故意不做"](#已知的故意不做)

---

## 环境要求

| 项 | 要求 |
|---|---|
| Go | 1.21 或更高 |
| 操作系统 | Windows / macOS / Linux |
| API Key | **必需**（或用其他 OpenAI 兼容服务） |

零第三方依赖，`go run` 直接跑，不需要 `go mod tidy`。

---

## 安装与运行

```bash
git clone https://github.com/Boygigi/go-agent.git
cd go-agent
```

### 单次执行

配置好 Key 之后（见下方 [配置模型](#配置模型)）：

```bash
go run ./cmd/agent -once "(3+5)*2 等于几"
```

输出：

```
模型: deepseek-chat @ https://api.deepseek.com/v1
工具: 3 个

[step 1] 模型请求 1 个工具调用
  -> calculator({"expression":"(3+5)*2"})
  <- 16
[step 2] 最终回答 (finish=stop)

=== 最终回答 ===
16

[token] prompt=1122 completion=38 total=1160
```

**先看懂循环的时序**：`messages` 怎么从 2 条长到 5 条，
每一步 `-> 工具(参数)` 和 `<- 结果` 分别对应数组里的哪条消息。

### 交互模式

```bash
go run ./cmd/agent
```

```
输入问题开始对话，输入 exit 退出。

> 1+1
[step 1] 模型请求 1 个工具调用
  -> calculator({"expression":"1+1"})
  <- 2
[step 2] 最终回答 (finish=stop)

2

> exit
```

注意每轮 `[token]` 都在增长——`messages` 会累积，这就是"记忆"的真相。

---

## 配置模型

### 方式一：.env 文件（推荐）

```bash
cp .env.example .env    # Windows: Copy-Item .env.example .env
```

编辑 `.env`：

```ini
DEEPSEEK_API_KEY=sk-你的真实key
```

然后直接 `go run ./cmd/agent`。

**注意**：`.env` 已在 `.gitignore` 中，不会被提交。`.env.example` 是模板，会提交。

### 方式二：环境变量

```bash
# DeepSeek（推荐，便宜且中文好）
export DEEPSEEK_API_KEY="sk-..."
go run ./cmd/agent
```

Windows PowerShell：

```powershell
$env:DEEPSEEK_API_KEY="sk-..."
go run ./cmd/agent
```

> `$env:` 只对当前窗口有效。要永久生效：
> `[Environment]::SetEnvironmentVariable("DEEPSEEK_API_KEY","sk-...","User")`

### 方式三：任意 OpenAI 兼容服务

```bash
export LLM_BASE_URL="http://localhost:11434/v1"   # Ollama
export LLM_API_KEY="ollama"
export LLM_MODEL="qwen2.5:7b"
go run ./cmd/agent
```

同样的方式适用于 vLLM、Moonshot、OneAPI 等。

### 优先级

```
命令行环境变量  >  .env 文件  >  代码默认值
```

已存在的环境变量不会被 `.env` 覆盖，方便临时测试。

### Key 格式自检

| 服务 | 前缀 | 长度 | 形态 |
|---|---|---|---|
| DeepSeek | `sk-` | 35 | 纯字母数字 |
| OpenAI | `sk-` | 48+ | 含 `-` 和 `_` |

如果拿到的是 `sk-ws-` 开头、长度 100+、含点号分隔的，那不是平台 API Key
（通常是某种会话令牌），会返回 401。

---

## 命令行参数

| 参数 | 默认值 | 说明 |
|---|---|---|
| `-once` | `""` | 只执行一次这个输入然后退出 |
| `-v` | `true` | 打印每一步的工具调用过程 |
| `-max-steps` | `15` | 最大步数（防死循环） |
| `-workdir` | `.` | `read_file` 可访问的根目录 |
| `-env` | `.env` | `.env` 文件路径 |

示例：

```bash
# 限制 3 步，观察刹车
go run ./cmd/agent -max-steps 3 -once "帮我查一下今天的新闻"

# 关闭详细输出
go run ./cmd/agent -once "2+2" -v=false

# 只允许读取 docs 目录
go run ./cmd/agent -workdir docs

# 使用另一份配置文件
go run ./cmd/agent -env ../my.env
```

---

## 代码地图

按阅读顺序，重点已标 ★：

| 文件 | 行数 | 为什么读它 |
|---|---|---|
| **`internal/agent/agent.go`** | 117 | ★★ **核心。整个 Agent 就是这一个 loop。** |
| `internal/llm/types.go` | 65 | 协议数据结构。重点看 `ToolCall` / `ToolCallID` |
| `internal/tools/registry.go` | 70 | 工具注册与分发 |
| `internal/tools/builtin.go` | 230 | 三个真实工具，含路径沙箱实现 |
| `internal/agent/agent_test.go` | 200 | ★★ **测试注释比代码更有信息量** |
| `internal/llm/client.go` | 78 | HTTP 客户端，看 `Chat()` 就是唯一的外部等待点 |
| `internal/tools/eval.go` | 136 | 手写递归下降解析器（计算器用） |
| `internal/envfile/envfile.go` | 70 | 零依赖 `.env` 解析，含 BOM 处理 |

### 核心循环长什么样

```go
for step := 0; step < a.cfg.MaxSteps; step++ {
    // 1. 问模型下一步
    resp, err := a.client.Chat(ctx, llm.ChatRequest{
        Messages: a.messages,
        Tools:    a.registry.Schemas(),
    })

    // 2. assistant 消息必须原样存回（含 ToolCalls）
    a.messages = append(a.messages, assistantMsg)

    // 3. 没有工具调用 => 最终答案
    if len(assistantMsg.ToolCalls) == 0 {
        return assistantMsg.Content, nil
    }

    // 4. 有工具调用 => 执行并回灌
    for _, call := range assistantMsg.ToolCalls {
        result, err := a.registry.Call(ctx, call.Function.Name, call.Function.Arguments)
        if err != nil {
            result = "ERROR: " + err.Error()  // 错误是信息，不是异常
        }
        a.messages = append(a.messages, llm.Message{
            Role:       llm.RoleTool,
            Content:    result,
            ToolCallID: call.ID,              // 配对，错了就 400
        })
    }
}
```

---

## 内置工具

| 工具 | 参数 | 教给你什么 |
|---|---|---|
| `calculator` | `expression` | 工具就是普通后端代码 |
| `http_fetch` | `url`, `max_size` | Agent 如何获得实时信息；**提示注入从哪进来** |
| `read_file` | `path` | **安全边界**：路径沙箱、越界拒绝 |

### 加一个自己的工具

```go
registry.Register(tools.Tool{
    Name:        "get_time",
    Description: "获取当前时间。需要知道时间时调用。",
    Parameters: json.RawMessage(`{
        "type": "object",
        "properties": {
            "timezone": {"type": "string", "description": "IANA 时区，如 Asia/Shanghai"}
        }
    }`),
    Execute: func(ctx context.Context, argsJSON string) (string, error) {
        return time.Now().Format(time.RFC3339), nil
    },
})
```

**关键认知：`Description` 就是 prompt。** 写得越清楚，模型用得越准。

---

## 五个必做的破坏性实验

跑通之后，**故意把代码改坏**，观察怎么坏。这是理解得最快的方式。

| # | 怎么改坏 | 会看到什么 | 你会明白 |
|---|---|---|---|
| 1 | 删掉 `a.messages = append(a.messages, assistantMsg)` | API 400 | `tool_calls` 消息是协议契约 |
| 2 | 把 `ToolCallID: call.ID` 改成 `""` | API 400 | 工具结果必须精确配对 |
| 3 | `-max-steps 1` | 报"未收敛" | 刹车是必需品 |
| 4 | 工具改成 `return "", err`（不回灌 `ERROR:`） | Agent 崩掉 | **错误是给模型的信息，不是给你的异常** |
| 5 | 把某个工具的 `Description` 改成 `"计算"` | 模型乱调或不调 | **工具描述就是 prompt** |

> 实验 1 和 2 只能靠真实模型观察到 400——这是服务端的协议校验，
> 本地测试里的假服务端同样不校验，所以别指望测试能替你发现。
> 其余三个现象真实模型也能复现。

---

## 测试

```bash
go test ./...           # 全部
go test ./... -v        # 详细
go test ./internal/agent -run TestAgentLoop -v
```

完全离线。用 `httptest` 伪造 LLM 服务端，能断言：

- ✅ 两轮调用的时序正确
- ✅ assistant 的 `tool_calls` 消息未丢失（最常见的 400 错误来源）
- ✅ 工具错误以 `ERROR:` 前缀回灌而非崩溃
- ✅ 最大步数刹车生效
- ✅ 文件工具拒绝 `../` 和绝对路径越界
- ✅ `.env` 解析正确处理 BOM、引号、export

**为什么能离线测？** 因为 Agent 的正确性不取决于模型聪不聪明，
取决于**消息数组的形状**。这是可以用断言锁死的。

---

## 常见问题

### 报错 "没有找到 API Key"

- 检查 `.env` 是否存在、是否在项目根目录
- 检查文件编码：Windows 上用 PowerShell 的 `Set-Content -Encoding utf8`
  会写 BOM，本项目已处理，但其他工具不一定
- 用 `go run ./cmd/agent -env 你的路径/.env` 显式指定

### 报错 401 Authentication Fails

Key 无效或格式不对。对照上面的 [Key 格式自检](#key-格式自检)。

### 报错 "达到最大步数 X，未能收敛"

模型陷入工具调用循环。排查方向：

1. 工具返回的信息是否足够？信息不足模型会反复重试
2. 工具描述是否有歧义？
3. 调大 `-max-steps` 观察它到底在循环什么

### 模型不调用工具，直接回答

正常现象。模型会自己判断，简单问题不值得调工具。

如果**该调却不调**，通常是工具 `Description` 写得不够明确。
比如 `"计算"` 就比 `"计算一个数学表达式，支持 + - * / 和括号"` 差很多。

### Windows 上双击 exe 打不开

项目不提供预编译二进制，用 `go run ./cmd/agent`。
如果自己编译了，双击会进入交互模式等待输入，看起来像"卡住"。

---

## 已知的"故意不做"

这是学习项目，以下都留作练习：

| 缺什么 | 为什么有价值 | 去哪看 |
|---|---|---|
| ❌ 流式输出（SSE） | 用户等 30 秒没反馈 = 产品失败 | 阶段 2 |
| ❌ 重试退避 | LLM API 的 429 / 5xx 是常态 | 阶段 2 |
| ❌ 滑动窗口 / 上下文压缩 | **Agent 工程 80% 的难点** | 阶段 2 |
| ❌ 并行工具调用 | Go 的主场（`errgroup`） | 阶段 2 |
| ❌ 会话持久化 | 重启就丢记忆 | 阶段 2 |
| ❌ 结构化输出约束 | 别解析自然语言，用 Schema | 阶段 3 |

每条的具体做法见 [学习路线](learning-path.md)。

---

## 相关文档

- **[学习路线](learning-path.md)** — 四阶段进阶 + 7 天实战计划
- **[README](../README.md)** — 项目简介
