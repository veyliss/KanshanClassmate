package zhihu

import (
	"bytes"
	"context"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"path/filepath"
)

const MaxUploadBytes int64 = 100 << 20

var errUploadSize = errors.New("upload size mismatch")

type uploadReader struct {
	reader    io.Reader
	remaining int64
}

func (r *uploadReader) Read(p []byte) (int, error) {
	if r.remaining == 0 {
		var extra [1]byte
		n, err := r.reader.Read(extra[:])
		if n != 0 {
			return 0, errUploadSize
		}
		return 0, err
	}
	if int64(len(p)) > r.remaining {
		p = p[:r.remaining]
	}
	n, err := r.reader.Read(p)
	r.remaining -= int64(n)
	if err == io.EOF && r.remaining > 0 {
		return n, errUploadSize
	}
	return n, err
}

func (c *Client) upload(ctx context.Context, path, partName, filename string, reader io.Reader, size int64, fields map[string]string, out any) error {
	if reader == nil || size <= 0 || size > MaxUploadBytes {
		return &Error{Code: "invalid_request", Message: "上传文件应非空且最大为 100 MiB。"}
	}
	// Stream the caller-supplied file between small multipart headers and boundary.
	var headers bytes.Buffer
	writer := multipart.NewWriter(&headers)
	for name, value := range fields {
		if err := writer.WriteField(name, value); err != nil {
			return err
		}
	}
	header := make(textproto.MIMEHeader)
	header.Set("Content-Disposition", mime.FormatMediaType("form-data", map[string]string{"name": partName, "filename": filename}))
	contentType := mime.TypeByExtension(filepath.Ext(filename))
	if partName == "file" {
		contentType = "application/pdf"
	}
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	header.Set("Content-Type", contentType)
	if _, err := writer.CreatePart(header); err != nil {
		return err
	}
	prefix := bytes.Clone(headers.Bytes())
	if err := writer.Close(); err != nil {
		return err
	}
	suffix := bytes.Clone(headers.Bytes()[len(prefix):])
	body := io.MultiReader(bytes.NewReader(prefix), &uploadReader{reader: reader, remaining: size}, bytes.NewReader(suffix))
	ctx, cancel := context.WithTimeout(ctx, c.config.UploadTimeout)
	defer cancel()
	req, err := c.request(ctx, http.MethodPost, path, nil, body)
	if err != nil {
		return err
	}
	req.ContentLength = int64(len(prefix)+len(suffix)) + size
	req.Header.Set("Content-Type", writer.FormDataContentType())
	resp, err := c.do(req)
	if err != nil {
		if errors.Is(err, errUploadSize) {
			return &Error{Code: "invalid_request", Message: "上传文件大小与声明大小不一致，请核对文件后重试。"}
		}
		return err
	}
	defer resp.Body.Close()
	return decodeEnvelope(ctx, resp.Body, out)
}
