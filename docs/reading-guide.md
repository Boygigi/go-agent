# 代码阅读指引

给准备精读源码的你。**按这个顺序读，每个文件都有要回答的具体问题。**

> 读完的标准不是"看懂了"，而是**能不看代码白板画出数据流**。

---

## 阅读顺序（建议 3~4 小时）

| 顺序 | 文件 | 行数 | 读之前先问自己 |
|---|---|---|---|
| 1 | `internal/llm/types.go` | 98 | 模型和工具之间传的到底是什么数据结构？ |
| 2 | `internal/tools/registry.go` | 97 | 工具是怎么"交给"模型的？ |
| 3 | `internal/agent/agent.go` | 156 | **★ 循环什么时候继续，什么时候停？** |
| 4 | `cmd/agent/main.go` | 164 | 这些零件怎么组装起来的？ |
| 5 | `internal/llm/client.go` | 97 | HTTP 请求长什么样？ |
| 6 | `internal/tools/builtin.go` | 266 | 一个"真实工具"要做什么？ |
| 7 | `internal/tools/eval.go` | 152 | （可跳）手写解析器，与 Agent 无关 |
| 8 | `internal/envfile/envfile.go` | 95 | （可跳）配置加载，与 Agent 无关 |

**前 4 个是必读**，加起来 515 行，一小时能读完。
后 4 个是配套，理解 Agent 不依赖它们。

---

## 一、`types.go` — 先搞清数据结构

98 行，全是 struct 定义。**重点看这四个字段**：

```go
type Message struct {
    Role       Role       // system / user / assistant / tool
    Content    string     // 文本内容
    ToolCalls  []ToolCall // ← 只在 assistant 消息里有值
    ToolCallID string     // ← 只在 tool 消息里有值
}
```

**这四个字段构成了 Agent 的全部通信协议。** 理解它们的配对关系，就理解了 80%：

```
assistant 消息:  ToolCalls[0].ID = "call_abc"
                          ↓ 配对
tool 消息:       ToolCallID      = "call_abc"
```

**读完要能回答**：

- 为什么 `FunctionCall.Arguments` 是 `string` 而不是 `map`？（因为模型输出的是 JSON 文本，它可能不合法）
- 一条 `role=tool` 的消息，如果 `ToolCallID` 是空的，会发生什么？（API 400）

---

## 二、`registry.go` — 工具怎么交给模型

97 行。核心就两个方法：

### `Schemas()` — 把工具"翻译"成模型能读的格式

```go
func (r *Registry) Schemas() []llm.Tool
```

它把 Go 的 `Tool` 结构体转成 JSON Schema。**这个返回值会原封不动发给 LLM API**。

模型看到的不是你的 Go 代码，而是这段 JSON：

```json
{
  "type": "function",
  "function": {
    "name": "calculator",
    "description": "计算一个数学表达式，支持 + - * / 和括号。",
    "parameters": { "type": "object", "properties": {} }
  }
}
```

**关键认知：`Description` 就是 prompt。** 模型完全靠这段文字决定要不要调用、什么时候调用。

### `Call()` — 按名字执行

```go
func (r *Registry) Call(ctx, name, argsJSON) (string, error)
```

注意它返回的是 `(string, error)` —— **字符串是给模型的，error 是给你的**。

而调用方（`agent.go`）必须把 error 也转成字符串喂回模型：

```go
result, execErr := a.registry.Call(...)
if execErr != nil {
    result = "ERROR: " + execErr.Error()  // ★ 关键
}
```

**读完要能回答**：

- 为什么 `Schemas()` 要对工具名排序？（因为顺序稳定才能命中 provider 的 prompt 缓存）
- `Register()` 里为什么要 `panic` 而不是返回 error？（注册期错误应该在启动时暴露，而不是运行时）

---

## 三、`agent.go` — 核心，只有 156 行

**这个文件要读三遍。**

### 第一遍：只看骨架，忽略所有细节

```go
func (a *Agent) Run(ctx, userInput) (string, error) {
    a.messages = append(a.messages, userMessage)      // 1. 记录用户输入

    for step := 0; step < a.cfg.MaxSteps; step++ {    // 2. 循环
        resp := a.client.Chat(ctx, req)               //    问模型
        a.messages = append(a.messages, assistantMsg) //    存回答

        if len(assistantMsg.ToolCalls) == 0 {         // 3. 没工具调用
            return assistantMsg.Content, nil          //    → 结束
        }

        for _, call := range assistantMsg.ToolCalls { // 4. 有工具调用
            result := a.registry.Call(...)            //    执行
            a.messages = append(a.messages, toolMsg)  //    存结果
        }                                             //    → 回到循环开头
    }
}
```

**就这五行。** 你已经会了。

### 第二遍：看 `messages` 数组是怎么长大的

这是最关键的一遍。假设用户问"2+3 是多少"，模型决定调 calculator：

**进入循环前**（2 条）：

```
[0] system     "你是一个严谨的助手..."
[1] user       "2+3 是多少"
```

**第一次迭代结束后**（4 条）：

```
[0] system     "你是一个严谨的助手..."
[1] user       "2+3 是多少"
[2] assistant  ToolCalls: [{ID:"call_abc", Name:"calculator", Args:{"expression":"2+3"}}]
[3] tool       ToolCallID:"call_abc", Content:"5"
```

**第二次迭代结束后**（5 条，结束）：

```
[0] system     ...
[1] user       "2+3 是多少"
[2] assistant  ToolCalls:[...]      ← 注意这行还在！
[3] tool       "5"
[4] assistant  "5"                  ← 没有 ToolCalls，所以返回
```

**注意 `[2]` 一直在。** 这就是为什么第 106 行必须原样 `append` 整个 `assistantMsg` —— 如果你删掉它，`[3]` 的 `ToolCallID` 就成了孤儿引用，API 会报 400。

### 第三遍：只看 `★` 注释的两处

第 103-106 行和第 127-131 行，是整个文件最重要的两个决策：

| 位置 | 代码 | 认知 |
|---|---|---|
| L106 | `a.messages = append(a.messages, assistantMsg)` | `tool_calls` 消息是协议契约，不是可选项 |
| L130 | `result = "ERROR: " + execErr.Error()` | **错误是给模型的信息，不是给你的异常** |

第二条尤其重要。对比一下两种写法：

```go
// ❌ 常见错误：把工具错误当成致命异常
result, err := tool.Execute(...)
if err != nil {
    return "", err        // Agent 在这里就死了
}

// ✅ 正确：错误也是信息
result, err := tool.Execute(...)
if err != nil {
    result = "ERROR: " + err.Error()   // 模型能看到，能自己纠正
}
a.messages = append(a.messages, toolMsg{Content: result})
```

**读完要能回答**：

- `MaxSteps` 循环跑完了还没 return，会发生什么？（第 147 行报"未收敛"）
- 如果模型一次返回 3 个工具调用，循环怎么处理？（第 121 行 `for` 逐个执行）
- 为什么 `assistantMsg.Role` 要手动赋值？（因为 API 返回的 message 未必带 role 字段）

---

## 四、`main.go` — 零件组装

164 行，但逻辑很直白：

```text
1. 解析 flag          (-once / -max-steps / -workdir / -env)
2. 加载 .env          (envfile.Load)
3. 解析配置            (resolveConfig: 环境变量 → baseURL/apiKey/model)
4. 创建 client        (llm.New)
5. 注册工具            (registry.Register × 3)
6. 创建 agent         (agent.New)
7. 跑                 (ag.Run)
```

**注意第 5 步**：三个 `Register` 调用就是 Agent 能力的全部来源。加一个工具，Agent 就多一项能力 —— 就这么简单。

**读完要能回答**：

- 如果我想加第 4 个工具，要改几行？（一行 `registry.Register(...)`）
- `-workdir` 参数为什么只传给 `read_file`？（因为只有文件工具需要沙箱根目录）

---

## 五、`client.go` — 唯一和外界通信的地方

97 行。核心只有一个方法：`Chat()`。

```go
func (c *Client) Chat(ctx, req) (*ChatResponse, error) {
    body := json.Marshal(req)                        // 序列化
    httpReq := NewRequestWithContext(POST, url, body)
    httpReq.Header.Set("Authorization", "Bearer "+apiKey)
    resp := c.HTTP.Do(httpReq)                       // ★ 唯一的外部等待点
    ...
}
```

**认知**：`Chat()` 被调用的次数 == Agent 的步数 == 你的成本乘数。

**读完要能回答**：

- 为什么用 `NewRequestWithContext` 而不是 `NewRequest`？（超时/取消要能穿透到 HTTP 层）
- 为什么只检查 `StatusCode != 200` 就报错？（简化版，生产环境要区分 429/500 做重试）

---

## 六、`builtin.go` — 真实工具长什么样

266 行，三个工具。**建议只精读 `read_file`**，因为它展示了最重要的工程问题：安全边界。

```go
func NewReadFile(root string) Tool {
    absRoot, _ := filepath.Abs(root)      // 启动时固定根目录
    return Tool{
        Execute: func(ctx, argsJSON) (string, error) {
            full, err := resolveInside(absRoot, args.Path)  // ★ 越界检查
            ...
        },
    }
}
```

`resolveInside` 做的事情：

```text
用户传 "../../Windows/win.ini"
  → filepath.Join(root, "../../Windows/win.ini")
  → filepath.Abs(...)                    = C:\Windows\win.ini
  → filepath.Rel(root, C:\Windows\...)   = ..\..\Windows\win.ini
  → 以 ".." 开头 → 拒绝
```

**认知：安全边界必须做在工具实现里，不能靠 prompt 约束。** 因为模型可能被注入攻击。

（前面实测过：模型请求读 `../../Windows/win.ini` 时被工具拒绝，模型如实说明了限制。）

---

## 七、配套文件（可以先跳过）

| 文件 | 为什么可以跳过 |
|---|---|
| `eval.go` | 手写递归下降解析器，纯算法练习，与 Agent 无关 |
| `envfile.go` | 配置加载，标准后端活，与 Agent 无关 |
| `*_test.go` | **不要跳过！** 见下节 |

---

## 八、测试文件：信息密度最高

**`agent_test.go` 的 233 行，注释比代码更有价值。**

它把"循环时序"变成了可断言的断言：

```go
// 期望的 messages 形状：
//   [0] system
//   [1] user
//   [2] assistant (with tool_calls)
//   [3] tool   (result)
//   [4] assistant (final answer)
wantRoles := []llm.Role{llm.RoleSystem, llm.RoleUser, llm.RoleAssistant, llm.RoleTool, llm.RoleAssistant}
```

**这个断言就是 Agent 的"形状定义"。** 看懂它，你就知道正确的 Agent 该产生什么样的消息序列。

它还断言了三件容易被忽略的事：

1. 第二轮请求里，最后一条必须是 `role=tool` 且 `tool_call_id` 匹配
2. assistant 的 `tool_calls` 消息**不能丢**（最常见的 400 错误）
3. 工具错误以 `ERROR:` 前缀回灌

**建议**：先读测试，再读实现。测试告诉你"应该怎样"，实现告诉你"怎么做到"。

---

## 九、读完后的自检

不看代码，回答这 6 个问题。能答上 5 个就算过关：

1. 一条完整的"工具调用"往返，`messages` 数组会增加几条消息？分别是什么 role？
2. `ToolCallID` 的作用是什么？置空会怎样？
3. 工具执行失败时，Agent 应该崩溃还是继续？为什么？
4. `MaxSteps` 是干什么的？不设会怎样？
5. 想给 Agent 加一个新能力，要改哪几行？
6. 为什么说"工具描述就是 prompt"？

---

## 十、然后动手改

读完一定要动手，否则会忘。按难度排序：

| 难度 | 任务 | 涉及文件 |
|---|---|---|
| ⭐ | 加一个 `get_time` 工具 | `main.go` |
| ⭐ | 改 `systemPrompt`，观察行为变化 | `main.go` |
| ⭐⭐ | 加 `-temperature` 参数 | `main.go`, `types.go`, `agent.go` |
| ⭐⭐ | 记录每一步耗时并打印 | `agent.go` |
| ⭐⭐⭐ | 加滑动窗口，限制历史长度 | `agent.go` |
| ⭐⭐⭐ | 并行执行同一轮的多个工具调用 | `agent.go` |

---

## 附：五个破坏性实验

读代码之外，最有效的是**把代码改坏**。完整清单见 [指南](guide.md#五个必做的破坏性实验)。

核心两个（必须在 `agent.go` 里动手）：

| 改什么 | 会看到 | 你会明白 |
|---|---|---|
| 删掉 L106 的 `append(assistantMsg)` | API 400 | `tool_calls` 是协议契约 |
| L130 改成 `return "", execErr` | Agent 崩溃 | 错误是信息，不是异常 |
