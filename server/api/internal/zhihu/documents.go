package zhihu

import (
	"context"
	"io"
	"math"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

type UploadedPDF struct {
	FileID string `json:"file_id"`
}

type DocumentTask struct {
	TaskID     string             `json:"task_id"`
	TaskStatus string             `json:"task_status"`
	Progress   *float64           `json:"progress,omitempty"`
	Result     *DocumentResult    `json:"result"`
	Error      *DocumentTaskError `json:"error"`
}

type DocumentResult struct {
	URL         string `json:"url"`
	Summary     string `json:"summary,omitempty"`
	ExpiresAtMS int64  `json:"expires_at_ms"`
}

type DocumentTaskError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type KnowledgeUploadResult struct {
	KnowledgeBaseID string `json:"KnowledgeBaseID"`
	RecallContentID string `json:"RecallContentID"`
	FileName        string `json:"FileName"`
	FileSize        int64  `json:"FileSize"`
	Title           string `json:"Title,omitempty"`
	Abstract        string `json:"Abstract,omitempty"`
	OriginURL       string `json:"OriginUrl,omitempty"`
}

// UploadPDF uploads a single resource for a later explicit CreatePDFTask call.
func (c *Client) UploadPDF(ctx context.Context, filename string, reader io.Reader, size int64) (*UploadedPDF, error) {
	name, err := documentFilename(filename, reader, size, true)
	if err != nil {
		return nil, err
	}
	var result UploadedPDF
	if err := c.upload(ctx, "/resources/v1/files", "file", name, reader, size, nil, &result); err != nil {
		return nil, err
	}
	if !documentID(result.FileID) {
		return nil, documentResponseError()
	}
	return &result, nil
}

func (c *Client) CreatePDFTask(ctx context.Context, fileID, idempotencyKey string) (*DocumentTask, error) {
	if !documentID(fileID) {
		return nil, &Error{Code: "invalid_request", Message: "请提供有效的 PDF 文件资源 ID。"}
	}
	return c.createDocumentTask(ctx, "/api/v1/pdf-parse/tasks", map[string]string{"file_id": fileID}, idempotencyKey)
}

func (c *Client) PDFTask(ctx context.Context, taskID string) (*DocumentTask, error) {
	return c.documentTask(ctx, "/api/v1/pdf-parse/tasks/", taskID)
}

func (c *Client) CreatePPTTask(ctx context.Context, resourceURL string, pages int, idempotencyKey string) (*DocumentTask, error) {
	if !pptResourceURL(resourceURL) || pages < 6 || pages > 21 {
		return nil, &Error{Code: "invalid_request", Message: "PPT 生成需要知乎回答或专栏文章链接，页数应为 6～21。"}
	}
	body := struct {
		ResourceURL string `json:"resource_url"`
		NumPages    int    `json:"num_pages"`
	}{ResourceURL: resourceURL, NumPages: pages}
	return c.createDocumentTask(ctx, "/api/v1/ppt-generation/tasks", body, idempotencyKey)
}

func (c *Client) PPTTask(ctx context.Context, taskID string) (*DocumentTask, error) {
	return c.documentTask(ctx, "/api/v1/ppt-generation/tasks/", taskID)
}

// UploadKnowledgeFile uploads exactly one caller-supplied file without retrying.
func (c *Client) UploadKnowledgeFile(ctx context.Context, filename string, reader io.Reader, size int64, baseID string) (*KnowledgeUploadResult, error) {
	name, err := documentFilename(filename, reader, size, false)
	if err != nil {
		return nil, err
	}
	fields := map[string]string{}
	if baseID != "" {
		if !knowledgeID(baseID) {
			return nil, &Error{Code: "invalid_request", Message: "知识库 ID 应为十进制字符串。"}
		}
		fields["KnowledgeBaseID"] = baseID
	}
	var result KnowledgeUploadResult
	if err := c.upload(ctx, "/api/v1/knowledge/files", "File", name, reader, size, fields, &result); err != nil {
		return nil, err
	}
	if !knowledgeID(result.KnowledgeBaseID) || result.RecallContentID == "" || result.FileName == "" || result.FileSize != size {
		return nil, documentResponseError()
	}
	return &result, nil
}

func (c *Client) createDocumentTask(ctx context.Context, endpoint string, body any, idempotencyKey string) (*DocumentTask, error) {
	if len(idempotencyKey) > 128 || (idempotencyKey != "" && strings.TrimSpace(idempotencyKey) == "") || strings.ContainsFunc(idempotencyKey, unicode.IsControl) {
		return nil, &Error{Code: "invalid_request", Message: "任务请求标识应为不超过 128 字节的有效文本。"}
	}
	var result DocumentTask
	if err := c.envelopeKey(ctx, http.MethodPost, endpoint, nil, body, &result, idempotencyKey); err != nil {
		return nil, err
	}
	if !documentID(result.TaskID) || !documentStatus(result.TaskStatus) {
		return nil, documentResponseError()
	}
	return &result, nil
}

func (c *Client) documentTask(ctx context.Context, prefix, taskID string) (*DocumentTask, error) {
	if !documentID(taskID) {
		return nil, &Error{Code: "invalid_request", Message: "请提供有效的文档任务 ID。"}
	}
	var result DocumentTask
	if err := c.envelope(ctx, http.MethodGet, prefix+url.PathEscape(taskID), nil, nil, &result); err != nil {
		return nil, err
	}
	if result.TaskID != taskID || !documentStatus(result.TaskStatus) || result.Progress == nil || math.IsNaN(*result.Progress) || *result.Progress < 0 || *result.Progress > 1 {
		return nil, documentResponseError()
	}
	if result.TaskStatus == "succeeded" {
		if result.Result == nil || !documentDownloadURL(result.Result.URL) || result.Result.ExpiresAtMS <= 0 {
			return nil, documentResponseError()
		}
	}
	if result.TaskStatus == "failed" && (result.Error == nil || result.Error.Code == "" || result.Error.Message == "") {
		return nil, documentResponseError()
	}
	return &result, nil
}

func documentFilename(filename string, reader io.Reader, size int64, pdfOnly bool) (string, error) {
	invalid := &Error{Code: "invalid_request", Message: "请提供有效的非空文件，单文件最大 100 MiB。"}
	if reader == nil || size <= 0 || size > MaxUploadBytes || !utf8.ValidString(filename) || strings.ContainsFunc(filename, unicode.IsControl) {
		return "", invalid
	}
	name := strings.TrimSpace(path.Base(strings.ReplaceAll(filename, "\\", "/")))
	if name == "" || name == "." || name == ".." || len(name) > 255 {
		return "", invalid
	}
	extension := strings.ToLower(path.Ext(name))
	if pdfOnly {
		if extension != ".pdf" {
			return "", &Error{Code: "invalid_request", Message: "PDF 解析仅接受 PDF 文件。"}
		}
		return name, nil
	}
	switch extension {
	case ".pdf", ".md", ".txt", ".ppt", ".pptx", ".xlsx", ".xls", ".docx", ".doc":
		return name, nil
	default:
		return "", &Error{Code: "invalid_request", Message: "该文件格式不受知识库上传接口支持。"}
	}
}

func documentID(id string) bool {
	if id == "" || len(id) > 256 {
		return false
	}
	for _, r := range id {
		if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-') {
			return false
		}
	}
	return true
}

var pptAnswerPath = regexp.MustCompile(`^/(?:question/[0-9]+/answer/[0-9]+|answer/[0-9]+)/?$`)
var pptArticlePath = regexp.MustCompile(`^/p/[0-9]+/?$`)

func pptResourceURL(value string) bool {
	u, err := url.Parse(value)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" {
		return false
	}
	switch strings.ToLower(u.Hostname()) {
	case "www.zhihu.com":
		return pptAnswerPath.MatchString(u.Path)
	case "zhuanlan.zhihu.com":
		return pptArticlePath.MatchString(u.Path)
	default:
		return false
	}
}

func documentDownloadURL(value string) bool {
	u, err := url.Parse(value)
	return err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil
}

func documentStatus(value string) bool {
	switch value {
	case "pending", "running", "succeeded", "failed":
		return true
	default:
		return false
	}
}

func documentResponseError() error {
	return &Error{Code: "invalid_response", Message: "知乎文档工具返回了不完整的结果。"}
}
