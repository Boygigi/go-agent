// Package envfile 提供极简的 .env 文件加载。
//
// 故意不引入 godotenv：这个东西只有 95 行，而且你会想把每一行都看懂。
//
// 支持语法：
//
//	KEY=value
//	KEY="value with spaces"
//	KEY='value with spaces'
//	export KEY=value
//	# 注释
//	空行
package envfile

import (
	"bufio"
	"fmt"
	"os"
	"strings"
)

// Load 读取 path 并把它里面的键值对注入进程环境变量。
//
// 关键语义（和 godotenv 一致）：
//   - 已存在的环境变量不会被覆盖。这样命令行临时设置的 KEY
//     优先级仍高于 .env 文件，符合直觉。
//   - 文件不存在时返回 nil，不算错误——.env 是可选的。
func Load(path string) error {
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil // 没有 .env 是正常情况
		}
		return fmt.Errorf("打开 %s 失败: %w", path, err)
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)

	lineNo := 0
	for scanner.Scan() {
		lineNo++
		line := scanner.Text()
		// 剥离 UTF-8 BOM。Windows 上用 PowerShell 的
		// `Set-Content -Encoding utf8` 或记事本保存会带上它，
		// 不处理的话第一行的 key 会变成 "\ufeffKEY"，永远匹配不上。
		line = strings.TrimPrefix(line, "\ufeff")

		key, value, ok := parseLine(line)
		if !ok {
			continue
		}
		if _, exists := os.LookupEnv(key); exists {
			continue // 已有的环境变量优先
		}
		if err := os.Setenv(key, value); err != nil {
			return fmt.Errorf("%s 第 %d 行设置 %s 失败: %w", path, lineNo, key, err)
		}
	}
	return scanner.Err()
}

// parseLine 解析一行。ok=false 表示这行应该跳过（空行/注释/格式不对）。
func parseLine(line string) (key, value string, ok bool) {
	line = strings.TrimSpace(line)
	if line == "" || strings.HasPrefix(line, "#") {
		return "", "", false
	}

	// 支持 `export KEY=value`
	line = strings.TrimPrefix(line, "export ")
	line = strings.TrimSpace(line)

	eq := strings.IndexByte(line, '=')
	if eq <= 0 {
		return "", "", false // 没有等号，或 key 为空
	}

	key = strings.TrimSpace(line[:eq])
	value = strings.TrimSpace(line[eq+1:])

	// 去掉包裹的引号
	if len(value) >= 2 {
		if (value[0] == '"' && value[len(value)-1] == '"') ||
			(value[0] == '\'' && value[len(value)-1] == '\'') {
			value = value[1 : len(value)-1]
		}
	}

	if key == "" {
		return "", "", false
	}
	return key, value, true
}
