// Command agent 是一个可运行的 Agent 学习项目。
//
// 用法：
//
//	go run ./cmd/agent                          # 交互模式
//	go run ./cmd/agent -once "输入一个问题"      # 单次执行
//
// 环境变量（二选一）：
//
//	DEEPSEEK_API_KEY  -> 使用 https://api.deepseek.com/v1, 模型 deepseek-chat
//	OPENAI_API_KEY    -> 使用 https://api.openai.com/v1,   模型 gpt-4o-mini
//	也可显式指定 LLM_BASE_URL / LLM_MODEL / LLM_API_KEY
package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"net/http/httptest"
	"os"
	"strings"

	"go-agent/internal/agent"
	"go-agent/internal/envfile"
	"go-agent/internal/llm"
	"go-agent/internal/tools"
)

const systemPrompt = `你是一个严谨的助手。

规则：
1. 需要精确计算时必须调用 calculator，不要自己心算。
2. 需要事实信息时调用 http_fetch，不要凭记忆编造。
3. 需要读取本地文件时调用 read_file。
4. 工具返回 ERROR 时，分析错误原因，修正参数后重试；不要直接放弃。
5. 最终回答用中文，简洁直接，不要复述工具的原始输出。`

func main() {
	once := flag.String("once", "", "只执行一次这个输入然后退出")
	verbose := flag.Bool("v", true, "打印每一步的工具调用过程")
	maxSteps := flag.Int("max-steps", 15, "最大步数（防死循环）")
	workDir := flag.String("workdir", ".", "read_file 工具可访问的根目录")
	mock := flag.Bool("mock", false, "不调用真实模型，用内置假模型演示 loop（无需 API Key）")
	envPath := flag.String("env", ".env", ".env 文件路径（不存在则忽略）")
	flag.Parse()

	// 加载 .env。注意：命令行已设置的环境变量优先级更高，不会被覆盖。
	if err := envfile.Load(*envPath); err != nil {
		fmt.Fprintln(os.Stderr, "读取 .env 出错:", err)
	}

	var baseURL, apiKey, model string
	var mockSrv *httptest.Server

	if *mock {
		mockSrv = startMockLLM()
		defer mockSrv.Close()
		baseURL, apiKey, model = mockSrv.URL, "mock-key", "mock-model"
		fmt.Println("*** MOCK 模式：不消耗真实 token，用于观察 loop 时序 ***")
	} else {
		var err error
		baseURL, apiKey, model, err = resolveConfig()
		if err != nil {
			fmt.Fprintln(os.Stderr, "配置错误:", err)
			fmt.Fprintln(os.Stderr, "\n先用 mock 模式体验：")
			fmt.Fprintln(os.Stderr, "  go run ./cmd/agent -mock -once \"(3+5)*2 等于几\"")
			fmt.Fprintln(os.Stderr, "\n或创建 .env 文件（推荐）：")
			fmt.Fprintln(os.Stderr, "  echo DEEPSEEK_API_KEY=sk-... > .env")
			fmt.Fprintln(os.Stderr, "\n或临时设置环境变量：")
			fmt.Fprintln(os.Stderr, `  $env:DEEPSEEK_API_KEY="sk-..."`)
			os.Exit(1)
		}
	}

	client := llm.New(baseURL, apiKey, model)

	registry := tools.NewRegistry()
	registry.Register(tools.NewCalculator())
	registry.Register(tools.NewHTTPFetch())
	registry.Register(tools.NewReadFile(*workDir))

	ag := agent.New(agent.Config{
		SystemPrompt: systemPrompt,
		MaxSteps:     *maxSteps,
		Verbose:      *verbose,
	}, client, registry)

	fmt.Printf("模型: %s @ %s\n", model, baseURL)
	fmt.Printf("工具: %d 个\n\n", len(registry.Schemas()))

	ctx := context.Background()

	if *once != "" {
		answer, err := ag.Run(ctx, *once)
		if err != nil {
			fmt.Fprintln(os.Stderr, "\n错误:", err)
			printUsage(ag)
			os.Exit(1)
		}
		fmt.Println("\n=== 最终回答 ===")
		fmt.Println(answer)
		printUsage(ag)
		return
	}

	// 交互模式。注意 messages 会跨轮次累积——这就是"记忆"。
	fmt.Println("输入问题开始对话，输入 exit 退出。")
	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)

	for {
		fmt.Print("\n> ")
		if !scanner.Scan() {
			break
		}
		input := strings.TrimSpace(scanner.Text())
		if input == "" {
			continue
		}
		if input == "exit" || input == "quit" {
			break
		}

		answer, err := ag.Run(ctx, input)
		if err != nil {
			fmt.Fprintln(os.Stderr, "错误:", err)
			continue
		}
		fmt.Println("\n" + answer)
	}
	printUsage(ag)
}

func printUsage(a *agent.Agent) {
	u := a.Usage()
	fmt.Printf("\n[token] prompt=%d completion=%d total=%d\n",
		u.PromptTokens, u.CompletionTokens, u.TotalTokens)
}

// resolveConfig 按优先级解析配置。
func resolveConfig() (baseURL, apiKey, model string, err error) {
	baseURL = os.Getenv("LLM_BASE_URL")
	apiKey = os.Getenv("LLM_API_KEY")
	model = os.Getenv("LLM_MODEL")

	if apiKey == "" {
		if k := os.Getenv("DEEPSEEK_API_KEY"); k != "" {
			apiKey = k
			if baseURL == "" {
				baseURL = "https://api.deepseek.com/v1"
			}
			if model == "" {
				model = "deepseek-chat"
			}
		} else if k := os.Getenv("OPENAI_API_KEY"); k != "" {
			apiKey = k
			if baseURL == "" {
				baseURL = "https://api.openai.com/v1"
			}
			if model == "" {
				model = "gpt-4o-mini"
			}
		}
	}

	if apiKey == "" {
		return "", "", "", fmt.Errorf("没有找到 API Key")
	}
	if baseURL == "" {
		return "", "", "", fmt.Errorf("设置了 LLM_API_KEY 但缺少 LLM_BASE_URL")
	}
	if model == "" {
		return "", "", "", fmt.Errorf("设置了 LLM_API_KEY 但缺少 LLM_MODEL")
	}
	return baseURL, apiKey, model, nil
}
