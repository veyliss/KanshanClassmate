package zhihu

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestConfigurationAndErrorOutputKeepSecretPrivate(t *testing.T) {
	t.Setenv("ZHIHU_BASE_URL", "https://developer.zhihu.com/api/v1/content/")
	t.Setenv("ZHIHU_ACCESS_SECRET", "private-test-credential")
	t.Setenv("ZHIHU_ZHIDA_MODEL", ModelThinking)
	t.Setenv("ZHIHU_TIMEOUT", "2m")
	client, err := FromEnv()
	if err != nil {
		t.Fatal(err)
	}
	status, _ := json.Marshal(client.Summary())
	if strings.Contains(string(status), "private-test-credential") || client.Summary().BaseURL != DefaultBaseURL ||
		client.Summary().TimeoutSeconds != 120 || !client.Summary().Configured {
		t.Fatalf("invalid safe summary: %s", status)
	}
	t.Setenv("ZHIHU_TIMEOUT", "invalid")
	if _, err := FromEnv(); err == nil || strings.Contains(err.Error(), "private-test-credential") {
		t.Fatal("invalid timeout accepted or credential leaked")
	}
}

func TestBusinessErrorTakesPrecedenceOverHTTPStatus(t *testing.T) {
	for _, status := range []int{http.StatusOK, http.StatusTooManyRequests} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(status)
			io.WriteString(w, `{"Code":30002,"Message":"private-test-credential","Data":null}`)
		}))
		client, _ := New(Config{BaseURL: server.URL, AccessSecret: "private-test-credential"})
		_, err := client.Quota(t.Context(), nil)
		server.Close()
		var apiError *Error
		if !errors.As(err, &apiError) || apiError.Code != "quota_exhausted" || apiError.BusinessCode != 30002 ||
			strings.Contains(err.Error(), "private-test-credential") {
			t.Fatalf("unexpected public error: %v", err)
		}
	}
}

func TestMissingCredentialAndCancellation(t *testing.T) {
	client, _ := New(Config{})
	_, err := client.Quota(t.Context(), nil)
	var apiError *Error
	if !errors.As(err, &apiError) || apiError.Code != "not_configured" {
		t.Fatalf("missing credential: %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	client, _ = New(Config{BaseURL: "http://127.0.0.1:1", AccessSecret: "private-test-credential"})
	_, err = client.Quota(ctx, nil)
	if !errors.Is(err, context.Canceled) || strings.Contains(err.Error(), "private-test-credential") {
		t.Fatalf("cancelled call: %v", err)
	}
}

func TestUploadSizeMismatchFailsWithoutRetry(t *testing.T) {
	for _, test := range []struct {
		name    string
		content string
		size    int64
	}{{"reader larger than declared", "abcdef", 3}, {"reader shorter than declared", "abc", 6}} {
		t.Run(test.name, func(t *testing.T) {
			var requests atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				if _, err := io.ReadAll(r.Body); err != nil {
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				io.WriteString(w, `{"Code":0,"Data":{"file_id":"file_test"}}`)
			}))
			defer server.Close()
			client, _ := New(Config{BaseURL: server.URL, AccessSecret: "test-credential", UploadTimeout: 2 * time.Second})
			_, err := client.UploadPDF(t.Context(), "test.pdf", strings.NewReader(test.content), test.size)
			// A failed upload can return before its server handler runs. Drain that
			// handler before counting this case's attempts.
			server.Close()
			var apiError *Error
			if !errors.As(err, &apiError) || apiError.Code != "invalid_request" {
				t.Fatalf("incorrect size was accepted: %v", err)
			}
			if requests.Load() > 1 {
				t.Fatal("upload was retried")
			}
		})
	}
}
