package zhihu

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type responseTransport func(*http.Request) (*http.Response, error)

func (f responseTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	return f(request)
}

type contextResponseReader struct{ ctx context.Context }

func (r contextResponseReader) Read([]byte) (int, error) {
	<-r.ctx.Done()
	return 0, r.ctx.Err()
}

func TestSynchronousResponseReadsPreserveCancellationAndTimeout(t *testing.T) {
	operations := []struct {
		name, success string
		call          func(context.Context, *Client) error
	}{
		{"envelope", `{"Code":0,"Data":[]}`, func(ctx context.Context, c *Client) error { _, err := c.Quota(ctx, nil); return err }},
		{"chat", `{"id":"fixture","choices":[{"message":{"content":"回答"},"finish_reason":"stop"}]}`, func(ctx context.Context, c *Client) error {
			_, err := c.Chat(ctx, ChatRequest{Messages: []Message{{Role: "user", Content: "问题"}}})
			return err
		}},
		{"upload", `{"Code":0,"Data":{"file_id":"file_fixture"}}`, func(ctx context.Context, c *Client) error {
			_, err := c.UploadPDF(ctx, "fixture.pdf", strings.NewReader("%PDF-test"), 9)
			return err
		}},
	}
	for _, operation := range operations {
		for _, status := range []int{http.StatusOK, http.StatusTooManyRequests} {
			for _, phase := range []string{"partial JSON", "awaiting EOF"} {
				for _, cause := range []string{"cancel", "timeout", "http client timeout"} {
					t.Run(operation.name+"/"+http.StatusText(status)+"/"+phase+"/"+cause, func(t *testing.T) {
						ctx, cancel := context.WithCancel(t.Context())
						defer cancel()
						var expected error = context.DeadlineExceeded
						config := Config{AccessSecret: "local-test", Timeout: 20 * time.Millisecond, UploadTimeout: 20 * time.Millisecond}
						body := operation.success
						code := "unavailable"
						if status != http.StatusOK {
							body, code = `{"Code":30002,"Data":null}`, "quota_exhausted"
						}
						if phase == "partial JSON" {
							body = `{"unfinished":`
							if status != http.StatusOK {
								code = "rate_limited"
							}
						}
						transport := responseTransport(func(request *http.Request) (*http.Response, error) {
							if request.Body != nil {
								if _, err := io.Copy(io.Discard, request.Body); err != nil {
									return nil, err
								}
								request.Body.Close()
							}
							if cause == "cancel" {
								cancel()
							}
							return &http.Response{
								StatusCode: status,
								Header:     http.Header{"Content-Type": {"application/json"}},
								Body:       io.NopCloser(io.MultiReader(strings.NewReader(body), contextResponseReader{request.Context()})),
							}, nil
						})
						config.HTTPClient = &http.Client{Transport: transport}
						if cause == "cancel" {
							expected = context.Canceled
							config.Timeout, config.UploadTimeout = 2*time.Second, 2*time.Second
						}
						if cause == "http client timeout" {
							config.HTTPClient.Timeout = 20 * time.Millisecond
							config.Timeout, config.UploadTimeout = 2*time.Second, 2*time.Second
						}
						client, err := New(config)
						if err != nil {
							t.Fatal(err)
						}
						err = operation.call(ctx, client)
						var problem *Error
						if !errors.Is(err, expected) || !errors.As(err, &problem) || problem.Code != code {
							t.Fatalf("lost read cancellation or error classification: got %v, want %s and %v", err, code, expected)
						}
						if status != http.StatusOK && problem.HTTPStatus != status {
							t.Fatalf("HTTP status lost: %d", problem.HTTPStatus)
						}
						if status != http.StatusOK && phase == "awaiting EOF" && problem.BusinessCode != 30002 {
							t.Fatalf("business code lost: %d", problem.BusinessCode)
						}
					})
				}
			}
		}
	}
}

func TestMalformedResponseKeepsOriginalErrorClassification(t *testing.T) {
	for _, operation := range []struct {
		name string
		call func(*Client) error
	}{
		{"envelope", func(client *Client) error { _, err := client.Quota(t.Context(), nil); return err }},
		{"chat", func(client *Client) error {
			_, err := client.Chat(t.Context(), ChatRequest{Messages: []Message{{Role: "user", Content: "问题"}}})
			return err
		}},
	} {
		for _, status := range []int{http.StatusOK, http.StatusUnauthorized, http.StatusTooManyRequests} {
			t.Run(operation.name+"/"+http.StatusText(status), func(t *testing.T) {
				client, err := New(Config{AccessSecret: "local-test", HTTPClient: &http.Client{Transport: responseTransport(func(request *http.Request) (*http.Response, error) {
					return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(`{"invalid":`)), Header: make(http.Header)}, nil
				})}})
				if err != nil {
					t.Fatal(err)
				}
				err = operation.call(client)
				var problem *Error
				if !errors.As(err, &problem) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
					t.Fatalf("unexpected format error: %v", err)
				}
				expected := map[int]string{http.StatusOK: "invalid_response", http.StatusUnauthorized: "auth_failed", http.StatusTooManyRequests: "rate_limited"}[status]
				if problem.Code != expected {
					t.Fatalf("format error classification changed: got %s, want %s", problem.Code, expected)
				}
			})
		}
	}
}
