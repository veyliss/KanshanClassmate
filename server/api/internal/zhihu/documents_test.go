package zhihu

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func documentTestClient(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	client, err := New(Config{BaseURL: server.URL, AccessSecret: "test-secret", HTTPClient: server.Client()})
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func TestDocumentTaskWorkflowUsesDocumentedFields(t *testing.T) {
	created := 0
	client := documentTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-secret" || r.Header.Get("X-Request-Timestamp") == "" {
			t.Error("missing document authentication")
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/resources/v1/files":
			if r.Method != http.MethodPost || r.ParseMultipartForm(1<<20) != nil {
				t.Error("invalid PDF upload request")
				return
			}
			file, header, err := r.FormFile("file")
			if err != nil {
				t.Error("PDF resource uses lowercase file field")
				return
			}
			defer file.Close()
			body, _ := io.ReadAll(file)
			if header.Filename != "手册.PDF" || string(body) != "%PDF-test" {
				t.Error("file data changed")
			}
			fmt.Fprint(w, `{"Code":0,"Data":{"file_id":"file_fixture"}}`)
		case "/api/v1/pdf-parse/tasks":
			var body map[string]any
			if json.NewDecoder(r.Body).Decode(&body) != nil || body["file_id"] != "file_fixture" || len(body) != 1 || r.Header.Get("Idempotency-Key") != "pdf-fixture" {
				t.Error("invalid PDF task body or idempotency header")
			}
			created++
			fmt.Fprint(w, `{"Code":0,"Data":{"task_id":"pdf_fixture","task_status":"pending"}}`)
		case "/api/v1/pdf-parse/tasks/pdf_fixture":
			if r.Method != http.MethodGet {
				t.Error("PDF task query should use GET")
			}
			fmt.Fprint(w, `{"Code":0,"Data":{"task_id":"pdf_fixture","task_status":"succeeded","progress":1,"result":{"url":"https://example.test/result.json?signature=test","summary":"摘要","expires_at_ms":1782800000000},"error":null}}`)
		case "/api/v1/ppt-generation/tasks":
			var body map[string]any
			if json.NewDecoder(r.Body).Decode(&body) != nil || body["resource_url"] != "https://www.zhihu.com/answer/123?utm_source=test" || body["num_pages"] != float64(12) || len(body) != 2 || r.Header.Get("Idempotency-Key") != "ppt-fixture" {
				t.Error("invalid PPT task body or idempotency header")
			}
			created++
			fmt.Fprint(w, `{"Code":0,"Data":{"task_id":"ppt_fixture","task_status":"pending"}}`)
		case "/api/v1/ppt-generation/tasks/ppt_fixture":
			fmt.Fprint(w, `{"Code":0,"Data":{"task_id":"ppt_fixture","task_status":"failed","progress":0,"result":null,"error":{"code":"generation_failed","message":"PPT generation failed"}}}`)
		default:
			t.Errorf("unexpected endpoint %s", r.URL.Path)
			w.WriteHeader(404)
		}
	})
	file, err := client.UploadPDF(t.Context(), "dir/手册.PDF", strings.NewReader("%PDF-test"), 9)
	if err != nil || file.FileID != "file_fixture" {
		t.Fatalf("upload: %v, %v", file, err)
	}
	task, err := client.CreatePDFTask(t.Context(), file.FileID, "pdf-fixture")
	if err != nil || task.TaskID != "pdf_fixture" {
		t.Fatalf("create PDF: %v, %v", task, err)
	}
	done, err := client.PDFTask(t.Context(), task.TaskID)
	if err != nil || done.Result == nil || done.Result.Summary != "摘要" {
		t.Fatalf("read PDF: %v, %v", done, err)
	}
	task, err = client.CreatePPTTask(t.Context(), "https://www.zhihu.com/answer/123?utm_source=test", 12, "ppt-fixture")
	if err != nil || task.TaskID != "ppt_fixture" {
		t.Fatalf("create PPT: %v, %v", task, err)
	}
	failed, err := client.PPTTask(t.Context(), task.TaskID)
	if err != nil || failed.Error == nil || failed.Error.Code != "generation_failed" || failed.Result != nil {
		t.Fatalf("read PPT: %v, %v", failed, err)
	}
	if created != 2 {
		t.Fatalf("unexpected create calls: %d", created)
	}
}

func TestKnowledgeUploadKeepsDecimalIDAndMultipartCase(t *testing.T) {
	calls := 0
	client := documentTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Path != "/api/v1/knowledge/files" || r.Method != http.MethodPost || r.ParseMultipartForm(1<<20) != nil {
			t.Error("invalid knowledge upload")
			return
		}
		file, header, err := r.FormFile("File")
		if err != nil {
			t.Error("knowledge upload uses uppercase File field")
			return
		}
		defer file.Close()
		if header.Filename != "notes.md" || r.FormValue("KnowledgeBaseID") != "7526139256098382426" {
			t.Error("knowledge ID or filename changed")
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"Code":0,"Data":{"KnowledgeBaseID":"7526139256098382426","RecallContentID":"content_fixture","FileName":"notes.md","FileSize":5}}`)
	})
	result, err := client.UploadKnowledgeFile(t.Context(), "C:\\docs\\notes.md", strings.NewReader("hello"), 5, "7526139256098382426")
	if err != nil || result.KnowledgeBaseID != "7526139256098382426" || calls != 1 {
		t.Fatalf("knowledge upload: %+v, %v, calls %d", result, err, calls)
	}
}

func TestInvalidDocumentInputsDoNotSendRequests(t *testing.T) {
	client := documentTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("invalid input reached the upstream")
		w.WriteHeader(500)
	})
	cases := []struct {
		name string
		call func() error
	}{
		{"empty file", func() error { _, err := client.UploadPDF(t.Context(), "a.pdf", strings.NewReader(""), 0); return err }},
		{"oversized file", func() error {
			_, err := client.UploadPDF(t.Context(), "a.pdf", strings.NewReader("x"), MaxUploadBytes+1)
			return err
		}},
		{"wrong format", func() error { _, err := client.UploadPDF(t.Context(), "a.txt", strings.NewReader("x"), 1); return err }},
		{"control filename", func() error {
			_, err := client.UploadPDF(t.Context(), "a\n.pdf", strings.NewReader("x"), 1)
			return err
		}},
		{"invalid UTF8 filename", func() error {
			_, err := client.UploadPDF(t.Context(), string([]byte{0xff})+".pdf", strings.NewReader("x"), 1)
			return err
		}},
		{"long byte filename", func() error {
			_, err := client.UploadKnowledgeFile(t.Context(), strings.Repeat("中", 85)+".md", strings.NewReader("x"), 1, "")
			return err
		}},
		{"invalid knowledge ID", func() error {
			_, err := client.UploadKnowledgeFile(t.Context(), "a.md", strings.NewReader("x"), 1, "1/2")
			return err
		}},
		{"invalid file ID", func() error { _, err := client.CreatePDFTask(t.Context(), "../file", ""); return err }},
		{"invalid task ID", func() error { _, err := client.PDFTask(t.Context(), "bad/task"); return err }},
		{"invalid key", func() error { _, err := client.CreatePDFTask(t.Context(), "file_test", "bad\nkey"); return err }},
		{"too few pages", func() error {
			_, err := client.CreatePPTTask(t.Context(), "https://www.zhihu.com/answer/1", 5, "")
			return err
		}},
		{"too many pages", func() error {
			_, err := client.CreatePPTTask(t.Context(), "https://www.zhihu.com/answer/1", 22, "")
			return err
		}},
		{"wrong resource host", func() error {
			_, err := client.CreatePPTTask(t.Context(), "https://www.zhihu.com.evil.test/answer/1", 12, "")
			return err
		}},
		{"question only", func() error {
			_, err := client.CreatePPTTask(t.Context(), "https://www.zhihu.com/question/1", 12, "")
			return err
		}},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			err := test.call()
			var apiErr *Error
			if !errors.As(err, &apiErr) || apiErr.Code != "invalid_request" {
				t.Fatalf("expected parameter error, got %v", err)
			}
		})
	}
}

func TestDocumentQueriesRejectIncompleteResults(t *testing.T) {
	for _, body := range []string{
		`{"task_id":"pdf_test","task_status":"unknown","progress":1}`,
		`{"task_id":"pdf_test","task_status":"running"}`,
		`{"task_id":"pdf_test","task_status":"running","progress":2}`,
		`{"task_id":"pdf_test","task_status":"succeeded","progress":1,"result":null}`,
		`{"task_id":"pdf_test","task_status":"succeeded","progress":1,"result":{"url":"javascript:alert(1)","expires_at_ms":123}}`,
		`{"task_id":"pdf_test","task_status":"failed","progress":0,"error":null}`,
	} {
		client := documentTestClient(t, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"Code":0,"Data":%s}`, body)
		})
		if _, err := client.PDFTask(t.Context(), "pdf_test"); err == nil {
			t.Fatalf("accepted incomplete result: %s", body)
		}
	}
}
