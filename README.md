# Go-agent

**一个手写的 Agent，用来替代"背框架 API"。**

[![Go](https://img.shields.io/badge/Go-1.21+-00ADD8?logo=go&logoColor=white)](https://go.dev)
[![License](https://img.shields.io/badge/license-MIT-green)](#license)
[![Deps](https://img.shields.io/badge/dependencies-0-brightgreen)](#)

零第三方依赖，约 1100 行 Go 代码，实现一个完整可用的 LLM Agent。

> **Agent = LLM + 工具 + 循环 + 上下文管理。**
> 剥掉所有框架的包装，它就这么多。

---

## 快速上手

**1. 配置 Key**

```bash
cp .env.example .env     # Windows: Copy-Item .env.example .env
```

编辑 `.env`，填入你的 Key（[DeepSeek 申请地址](https://platform.deepseek.com/api_keys)）：

```ini
DEEPSEEK_API_KEY=sk-你的真实key
```

**2. 运行**

```bash
go run ./cmd/agent -once "(3+5)*2 等于几"
```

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

**两轮模型调用，一次工具执行。** 这就是 Agent 的全部。

> 没有 Key 也能跑 `go test ./...` —— 测试用 `httptest` 伪造服务端，完全离线。

---

## 支持的服务

复制模板，填入 Key，直接跑。

| 服务 | 配置 |
|---|---|
| **DeepSeek**（推荐） | `DEEPSEEK_API_KEY=sk-...` |
| OpenAI | `OPENAI_API_KEY=sk-...` |
| 任意兼容服务 | `LLM_BASE_URL` + `LLM_API_KEY` + `LLM_MODEL` |

Ollama、vLLM、Moonshot、OneAPI 都走第三种。详细配置见 **[指南](docs/guide.md)**。

---

## 它能做什么

| 能力 | 说明 |
|---|---|
| 🧮 **工具调用** | 模型自主决定何时调用、传什么参数 |
| 🔁 **多轮循环** | 工具结果回灌，模型继续推理直到收敛 |
| 🛡️ **错误自愈** | 工具报错作为信息返回给模型，而非崩溃 |
| 🔒 **路径沙箱** | 文件工具拒绝越界访问，有测试守护 |
| 💬 **多轮记忆** | `messages` 累积，跨轮次保持上下文 |
| 📊 **Token 计量** | 每次调用统计用量，成本可控 |

内置工具：`calculator` · `http_fetch` · `read_file`

---

## 为什么不用框架

因为框架恰好隐藏了你最该理解的三件事：

1. 模型是怎么"决定"调用工具的？
2. 那个循环什么时候停？
3. 上下文 token 为什么越用越多？

**先手写一遍，你才能看穿任何框架在做什么、哪里有问题。**

核心 loop 只有 [`156 行`](internal/agent/agent.go)：

```go
for step := 0; step < MaxSteps; step++ {
    resp := LLM(messages, tools)          // 问模型下一步
    if len(resp.ToolCalls) == 0 {
        return resp.Content               // 收敛，结束
    }
    for _, call := range resp.ToolCalls { // 执行工具
        messages = append(messages, Result(call))
    }                                     // 结果回灌，继续循环
}
```

---

## 文档

| 文档 | 内容 |
|---|---|
| **[代码阅读指引](docs/reading-guide.md)** | **★ 准备读源码就先看这个**：阅读顺序 + 每步要回答的问题 |
| **[使用指南](docs/guide.md)** | 完整使用说明、配置、代码地图、调试技巧 |
| **[学习路线](docs/learning-path.md)** | 四阶段进阶路径 + 7 天实战计划 |

---

## 项目结构

```
cmd/agent/          入口
internal/agent/     ★ 核心 loop（156 行）
internal/llm/       OpenAI 协议客户端
internal/tools/     工具注册表 + 三个内置工具
internal/envfile/   零依赖 .env 解析
```

---

## 测试

```bash
go test ./...
```

完全离线。用 `httptest` 伪造 LLM 服务端，断言循环时序、`tool_calls` 配对、
错误回灌、步数刹车、路径越界拒绝。

---

## License

MIT
