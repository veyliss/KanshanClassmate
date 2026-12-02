package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestListIsOfflineAndHidesCredential(t *testing.T) {
	t.Setenv("ZHIHU_BASE_URL", "http://127.0.0.1:1")
	t.Setenv("ZHIHU_ACCESS_SECRET", "fixture-secret-for-cli")
	t.Setenv("ZHIHU_ZHIDA_MODEL", "zhida-thinking-1p5")
	var out, errOut bytes.Buffer
	if err := run(t.Context(), nil, &out, &errOut); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "fixture-secret-for-cli") {
		t.Fatal("list exposed the credential")
	}
	var result struct {
		Config struct {
			Configured bool   `json:"configured"`
			Model      string `json:"model"`
		} `json:"config"`
		Tools []toolInfo `json:"tools"`
	}
	if err := json.Unmarshal(out.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if !result.Config.Configured || result.Config.Model != "zhida-thinking-1p5" || len(result.Tools) != 16 {
		t.Fatal("missing configured tools or model")
	}
}

func TestEnvFileKeepsSystemValuesAndValidatesBeforeLoading(t *testing.T) {
	t.Setenv("ZHIHU_ACCESS_SECRET", "system-secret")
	const key = "ZHIHU_CLI_TEST_VALUE"
	t.Setenv(key, "")
	os.Unsetenv(key)
	t.Setenv("OTHER_CLI_TEST_VALUE", "unchanged")
	path := filepath.Join(t.TempDir(), "local.env")
	if err := os.WriteFile(path, []byte("ZHIHU_ACCESS_SECRET='file-secret'\nOTHER_CLI_TEST_VALUE=overridden\n"+key+"=\"ready\\nnext\" # example\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := loadEnvFile(path); err != nil {
		t.Fatal(err)
	}
	if os.Getenv("ZHIHU_ACCESS_SECRET") != "system-secret" || os.Getenv("OTHER_CLI_TEST_VALUE") != "unchanged" || os.Getenv(key) != "ready\nnext" {
		t.Fatal("incorrect environment precedence or quote decoding")
	}
	os.Unsetenv(key)
	if err := os.WriteFile(path, []byte(key+"=must-not-load\nZHIHU_BROKEN=\"secret"), 0600); err != nil {
		t.Fatal(err)
	}
	err := loadEnvFile(path)
	if err == nil || strings.Contains(err.Error(), "secret") || os.Getenv(key) != "" {
		t.Fatal("malformed configuration leaked data or applied partial values")
	}
}

func TestCallRejectsUnknownToolsAndArguments(t *testing.T) {
	t.Setenv("ZHIHU_BASE_URL", "http://127.0.0.1:1")
	t.Setenv("ZHIHU_ACCESS_SECRET", "")
	for _, args := range [][]string{
		{"call", "unknown"},
		{"call", "search_zhihu", "--file", "example.pdf"},
		{"call", "search_zhihu", "--stream"},
		{"call", "search_zhihu", "--input", `{"query":"Go","unknown":true}`},
		{"call", "search_zhihu", "--input", `{"query":"Go"}{}`},
		{"call", "upload_pdf"},
	} {
		var out, errOut bytes.Buffer
		if err := run(t.Context(), args, &out, &errOut); err == nil || out.Len() != 0 {
			t.Fatalf("invalid invocation was accepted: %v", args)
		}
	}
}
