package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"

	"kanshan.local/api/internal/zhihu"
)

func callTool(ctx context.Context, client *zhihu.Client, name, input, file string, stream bool, out io.Writer) (any, error) {
	switch name {
	case "zhida":
		var request struct {
			Model    string          `json:"model"`
			Messages []zhihu.Message `json:"messages"`
		}
		if err := decodeInput(input, &request); err != nil {
			return nil, err
		}
		chat := zhihu.ChatRequest{Model: request.Model, Messages: request.Messages, Stream: stream}
		if stream {
			encoder := json.NewEncoder(out)
			return nil, client.ChatStream(ctx, chat, func(chunk zhihu.ChatChunk) error { return encoder.Encode(chunk) })
		}
		return client.Chat(ctx, chat)
	case "search_zhihu":
		var request struct {
			Query string `json:"query"`
			Count int    `json:"count"`
		}
		if err := decodeInput(input, &request); err != nil {
			return nil, err
		}
		return client.SearchZhihu(ctx, zhihu.SearchOptions{Query: request.Query, Count: request.Count})
	case "search_global":
		var request struct {
			Query    string `json:"query"`
			Count    int    `json:"count"`
			Filter   string `json:"filter"`
			SearchDB string `json:"search_db"`
		}
		if err := decodeInput(input, &request); err != nil {
			return nil, err
		}
		return client.SearchGlobal(ctx, zhihu.GlobalSearchOptions{
			Query: request.Query, Count: request.Count, Filter: request.Filter, SearchDB: request.SearchDB,
		})
	case "hot_topics":
		var request struct {
			Limit int `json:"limit"`
		}
		if err := decodeInput(input, &request); err != nil {
			return nil, err
		}
		return client.HotTopics(ctx, request.Limit)
	case "recommend_questions":
		var request struct {
			Query *string `json:"query"`
			Count int     `json:"count"`
		}
		if err := decodeInput(input, &request); err != nil {
			return nil, err
		}
		return client.RecommendQuestions(ctx, zhihu.RecommendationOptions{Query: request.Query, Count: request.Count})
	case "question_answers":
		var request struct {
			QuestionURL string `json:"question_url"`
			Offset      int64  `json:"offset"`
			Limit       int    `json:"limit"`
		}
		if err := decodeInput(input, &request); err != nil {
			return nil, err
		}
		return client.QuestionAnswers(ctx, zhihu.QuestionAnswersOptions{
			QuestionURL: request.QuestionURL, Offset: request.Offset, Limit: request.Limit,
		})
	case "quota":
		var request struct {
			APIIDs []string `json:"api_ids"`
		}
		if err := decodeInput(input, &request); err != nil {
			return nil, err
		}
		return client.Quota(ctx, request.APIIDs)
	case "knowledge_bases":
		var request struct {
			Scope string `json:"scope"`
		}
		if err := decodeInput(input, &request); err != nil {
			return nil, err
		}
		return client.KnowledgeBases(ctx, request.Scope)
	case "knowledge_items":
		var request struct {
			BaseID string `json:"base_id"`
			Cursor string `json:"cursor"`
			Limit  int    `json:"limit"`
		}
		if err := decodeInput(input, &request); err != nil {
			return nil, err
		}
		return client.KnowledgeItems(ctx, request.BaseID, request.Cursor, request.Limit)
	case "search_knowledge":
		var request struct {
			Query            string   `json:"query"`
			KnowledgeBaseIDs []string `json:"knowledge_base_ids"`
			RecallScopes     []string `json:"recall_scopes"`
			Limit            int      `json:"limit"`
		}
		if err := decodeInput(input, &request); err != nil {
			return nil, err
		}
		return client.SearchKnowledge(ctx, zhihu.KnowledgeSearchOptions{
			Query: request.Query, KnowledgeBaseIDs: request.KnowledgeBaseIDs,
			RecallScopes: request.RecallScopes, Limit: request.Limit,
		})
	case "upload_pdf":
		if err := decodeInput(input, &struct{}{}); err != nil {
			return nil, err
		}
		reader, size, err := openUpload(file)
		if err != nil {
			return nil, err
		}
		defer reader.Close()
		return client.UploadPDF(ctx, filepath.Base(file), reader, size)
	case "create_pdf_task":
		var request struct {
			FileID         string `json:"file_id"`
			IdempotencyKey string `json:"idempotency_key"`
		}
		if err := decodeInput(input, &request); err != nil {
			return nil, err
		}
		return client.CreatePDFTask(ctx, request.FileID, request.IdempotencyKey)
	case "pdf_task", "ppt_task":
		var request struct {
			TaskID string `json:"task_id"`
		}
		if err := decodeInput(input, &request); err != nil {
			return nil, err
		}
		if name == "pdf_task" {
			return client.PDFTask(ctx, request.TaskID)
		}
		return client.PPTTask(ctx, request.TaskID)
	case "create_ppt_task":
		var request struct {
			ResourceURL    string `json:"resource_url"`
			NumPages       int    `json:"num_pages"`
			IdempotencyKey string `json:"idempotency_key"`
		}
		if err := decodeInput(input, &request); err != nil {
			return nil, err
		}
		return client.CreatePPTTask(ctx, request.ResourceURL, request.NumPages, request.IdempotencyKey)
	case "upload_knowledge_file":
		var request struct {
			BaseID string `json:"base_id"`
		}
		if err := decodeInput(input, &request); err != nil {
			return nil, err
		}
		reader, size, err := openUpload(file)
		if err != nil {
			return nil, err
		}
		defer reader.Close()
		return client.UploadKnowledgeFile(ctx, filepath.Base(file), reader, size, request.BaseID)
	default:
		return nil, errors.New("未知工具，请运行 list 查看工具目录。")
	}
}

func openUpload(path string) (*os.File, int64, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, 0, errors.New("无法打开指定的上传文件。")
	}
	if !info.Mode().IsRegular() {
		return nil, 0, errors.New("上传路径应为可读取的普通文件。")
	}
	return openUploadAfterStat(path, info)
}

func openUploadAfterStat(path string, expected os.FileInfo) (*os.File, int64, error) {
	file, err := openUploadDescriptor(path)
	if err != nil {
		return nil, 0, errors.New("无法打开指定的上传文件。")
	}
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || !os.SameFile(expected, info) {
		file.Close()
		return nil, 0, errors.New("上传路径应为稳定可读取的普通文件，请重新选择文件。")
	}
	return file, info.Size(), nil
}
