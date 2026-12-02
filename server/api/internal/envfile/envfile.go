// Package envfile reads selected server settings from a local dotenv file.
package envfile

import (
	"bufio"
	"fmt"
	"os"
	"strconv"
	"strings"
	"unicode"
)

func Load(path string, include func(string) bool) error {
	file, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("无法打开指定的环境配置文件: %w", err)
	}
	defer file.Close()
	values := make(map[string]string)
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 4096), 1<<20)
	lineNumber := 0
	for scanner.Scan() {
		lineNumber++
		line := strings.TrimSpace(scanner.Text())
		line = strings.TrimPrefix(line, "export ")
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, found := strings.Cut(line, "=")
		key = strings.TrimSpace(key)
		if !include(key) {
			continue
		}
		if !found || !validEnvKey(key) {
			return fmt.Errorf("环境配置文件第 %d 行的变量名无效", lineNumber)
		}
		value, err = envValue(value)
		if err != nil {
			return fmt.Errorf("环境配置文件第 %d 行的值格式无效", lineNumber)
		}
		values[key] = value
	}
	if scanner.Err() != nil {
		return fmt.Errorf("无法完整读取环境配置文件")
	}
	// Parse the entire file before applying values, so malformed input has no partial effect.
	for key, value := range values {
		if _, exists := os.LookupEnv(key); !exists {
			if err := os.Setenv(key, value); err != nil {
				return fmt.Errorf("无法加载环境配置变量 %s", key)
			}
		}
	}
	return nil
}

func validEnvKey(key string) bool {
	for _, r := range key {
		if r != '_' && (r < 'A' || r > 'Z') && (r < '0' || r > '9') {
			return false
		}
	}
	return true
}

func envValue(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", nil
	}
	if value[0] == '\'' || value[0] == '"' {
		quote := value[0]
		closing := -1
		escaped := false
		for i := 1; i < len(value); i++ {
			if quote == '"' && !escaped && value[i] == '\\' {
				escaped = true
				continue
			}
			if value[i] == quote && !escaped {
				closing = i
				break
			}
			escaped = false
		}
		if closing < 0 {
			return "", fmt.Errorf("unterminated quote")
		}
		after := strings.TrimSpace(value[closing+1:])
		if after != "" && !strings.HasPrefix(after, "#") {
			return "", fmt.Errorf("unexpected trailing text")
		}
		if quote == '\'' {
			return value[1:closing], nil
		}
		return strconv.Unquote(value[:closing+1])
	}
	for i, r := range value {
		if r == '#' && (i == 0 || unicode.IsSpace(rune(value[i-1]))) {
			value = strings.TrimSpace(value[:i])
			break
		}
	}
	if strings.ContainsRune(value, 0) {
		return "", fmt.Errorf("invalid environment value")
	}
	return value, nil
}
