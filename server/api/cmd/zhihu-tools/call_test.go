package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestCallUsesTypedSearchAndPreservesZhidaStream(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.Header.Get("Authorization") != "Bearer cli-test-secret" || r.Header.Get("X-Request-Timestamp") == "" {
			t.Error("missing authentication or request timestamp")
		}
		switch r.URL.Path {
		case "/api/v1/content/zhihu_search":
			if r.URL.Query().Get("Query") != "Go & 并发" || r.URL.Query().Get("Count") != "3" {
				t.Error("search request lost CLI input")
			}
			fmt.Fprint(w, `{"Code":0,"Message":"success","Data":{"Items":[],"HasMore":false}}`)
		case "/v1/chat/completions":
			var body struct {
				Model    string            `json:"model"`
				Messages []json.RawMessage `json:"messages"`
				Stream   bool              `json:"stream"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Model != "zhida-thinking-1p5" || !body.Stream || len(body.Messages) != 1 {
				t.Error("stream request lost CLI input")
			}
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "data: {\"id\":\"cli-chat\",\"choices\":[{\"delta\":{\"reasoning_content\":\"思考片段\"},\"finish_reason\":null}]}\n\n")
			fmt.Fprint(w, "data: {\"id\":\"cli-chat\",\"choices\":[{\"delta\":{\"content\":\"最终回答\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
		case "/resources/v1/files":
			reader, err := r.MultipartReader()
			if err != nil {
				t.Error(err)
				return
			}
			part, err := reader.NextPart()
			if err != nil || part.FormName() != "file" || part.FileName() != "fixture.pdf" {
				t.Error("upload used incorrect field or filename")
				return
			}
			content, err := io.ReadAll(part)
			if err != nil || string(content) != "%PDF-fixture" {
				t.Error("upload changed supplied content")
			}
			fmt.Fprint(w, `{"Code":0,"Data":{"file_id":"file_cli_fixture"}}`)
		default:
			t.Error("unexpected tool endpoint")
			w.WriteHeader(404)
		}
	}))
	defer server.Close()
	t.Setenv("ZHIHU_BASE_URL", server.URL)
	t.Setenv("ZHIHU_ACCESS_SECRET", "cli-test-secret")
	t.Setenv("ZHIHU_ZHIDA_MODEL", "zhida-fast-1p5")
	runCommand := func(args ...string) string {
		t.Helper()
		var out, errOut bytes.Buffer
		if err := run(t.Context(), args, &out, &errOut); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(out.String(), "cli-test-secret") {
			t.Fatal("command exposed the credential")
		}
		return out.String()
	}
	result := runCommand("call", "search_zhihu", "--input", `{"query":"Go & 并发","count":3}`)
	if !strings.Contains(result, `"Items":[]`) {
		t.Fatal("search result was not returned")
	}
	result = runCommand("call", "zhida", "--stream", "--input", `{"model":"zhida-thinking-1p5","messages":[{"role":"user","content":"解释Channel"}]}`)
	if !strings.Contains(result, `"reasoning_content":"思考片段"`) || !strings.Contains(result, `"content":"最终回答"`) {
		t.Fatal("stream fields were dropped")
	}
	file := filepath.Join(t.TempDir(), "fixture.pdf")
	if err := os.WriteFile(file, []byte("%PDF-fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	result = runCommand("call", "upload_pdf", "--file", file)
	if !strings.Contains(result, `"file_id":"file_cli_fixture"`) || requests.Load() != 3 {
		t.Fatal("upload was not returned or the CLI repeated a request")
	}
}
