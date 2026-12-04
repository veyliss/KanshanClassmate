package handler

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"kanshan.local/api/internal/provider"
	"kanshan.local/api/internal/repository"
)

type teacher interface {
	SearchSources(context.Context, provider.SourceSearchOptions) ([]provider.Source, error)
	Teach(context.Context, []provider.Turn, func(string) error) error
}

type chatAPI struct {
	db      *sql.DB
	teacher teacher
}

func registerChat(routes *gin.RouterGroup, db *sql.DB, client *provider.Client) {
	api := chatAPI{db, client}
	path := "/conversations/:conversation_id/messages"
	routes.GET(path, api.history)
	routes.POST(path, api.reply)
	routes.GET(path+"/:message_id/learning-result", api.readLearningResult)
	routes.PUT(path+"/:message_id/learning-result", api.saveLearningResult)
}

func chatError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, sql.ErrNoRows):
		fail(c, 404, "not_found", "找不到这段学习对话或指定的阶段。")
	case errors.Is(err, repository.ErrReplyReference):
		fail(c, 404, "reply_not_found", "找不到引用的回复，可以移除引用后再试。")
	case errors.Is(err, repository.ErrReplyConclusion):
		fail(c, 404, "conclusion_not_found", "找不到这条阶段结论，请重新打开笔记。")
	case errors.Is(err, repository.ErrReplyExcerpt):
		fail(c, 404, "excerpt_not_found", "找不到这段自测摘录，请重新打开笔记。")
	case errors.Is(err, repository.ErrEvidenceTarget):
		fail(c, 404, "evidence_target_missing", "找不到这次自测题或待验证结论。")
	case errors.Is(err, repository.ErrLearningResultConflict):
		fail(c, 409, "learning_result_conflict", "这条结果已更新，请核对后重新确认。")
	case errors.Is(err, repository.ErrReplyConflict):
		fail(c, 409, "idempotency_conflict", "该请求标识已经用于其他内容。")
	case errors.Is(err, repository.ErrReplyBusy):
		fail(c, 409, "in_progress", "看山正在回复。请稍后刷新对话。")
	default:
		storageFailure(c, err)
	}
}

func (api chatAPI) history(c *gin.Context) {
	items, err := repository.ChatHistory(c.Request.Context(), api.db, c.GetString("user_id"), c.Param("conversation_id"))
	if err != nil {
		chatError(c, err)
		return
	}
	c.JSON(200, items)
}

func sendEvent(c *gin.Context, name string, data any) error {
	if err := c.Request.Context().Err(); err != nil {
		return err
	}
	body, err := json.Marshal(data)
	if err != nil {
		return err
	}
	if _, err = fmt.Fprintf(c.Writer, "event: %s\ndata: %s\n\n", name, body); err != nil {
		return err
	}
	c.Writer.Flush()
	return nil
}

func (api chatAPI) reply(c *gin.Context) {
	var input struct {
		Content       string  `json:"content"`
		StepID        *string `json:"step_id"`
		ReplyToID     string  `json:"reply_to_id"`
		ConclusionID  string  `json:"conclusion_id"`
		ExcerptID     string  `json:"excerpt_id"`
		EvidenceForID string  `json:"evidence_for_id"`
	}
	key := c.GetHeader("Idempotency-Key")
	decoder := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 64<<10))
	if strings.TrimSpace(key) == "" || utf8.RuneCountInString(key) > 128 || decoder.Decode(&input) != nil || decoder.Decode(&struct{}{}) != io.EOF ||
		strings.TrimSpace(input.Content) == "" || utf8.RuneCountInString(input.Content) > 8000 {
		fail(c, 400, "invalid_request", "请输入 1～8000 个字符，并附上本轮请求标识。")
		return
	}
	stepID := ""
	if input.StepID != nil {
		stepID = *input.StepID
		if strings.TrimSpace(stepID) == "" {
			fail(c, 400, "invalid_request", "学习阶段标识不能为空。")
			return
		}
	}
	replyToID := strings.TrimSpace(input.ReplyToID)
	if utf8.RuneCountInString(replyToID) > 128 {
		fail(c, 400, "invalid_request", "回复引用不正确。")
		return
	}
	conclusionID := strings.TrimSpace(input.ConclusionID)
	if utf8.RuneCountInString(conclusionID) > 128 || (conclusionID != "" && replyToID != "") {
		fail(c, 400, "invalid_request", "请选择一条阶段结论或回复来继续学习。")
		return
	}
	excerptID := strings.TrimSpace(input.ExcerptID)
	if utf8.RuneCountInString(excerptID) > 128 || (excerptID != "" && (replyToID != "" || conclusionID != "")) {
		fail(c, 400, "invalid_request", "笔记自测只接受一段摘录。")
		return
	}
	evidenceForID := strings.TrimSpace(input.EvidenceForID)
	if utf8.RuneCountInString(evidenceForID) > 128 || (evidenceForID != "" && (replyToID != "" || conclusionID != "" || excerptID != "")) {
		fail(c, 400, "invalid_request", "请选择要提交结果的一条实验或自测题。")
		return
	}
	ctx := c.Request.Context()
	userID, conversationID := c.GetString("user_id"), c.Param("conversation_id")
	related := repository.ReplyContext{ReplyToID: replyToID, ConclusionID: conclusionID, ExcerptID: excerptID, EvidenceForID: evidenceForID}
	round, err := repository.StartReplyWithContext(ctx, api.db, userID, conversationID, key, input.Content, stepID, related)
	if err != nil {
		chatError(c, err)
		return
	}
	c.Header("Content-Type", "text/event-stream; charset=utf-8")
	c.Header("Cache-Control", "no-store")
	c.Header("X-Accel-Buffering", "no")
	meta := gin.H{"user_message_id": round.UserMessageID, "assistant_message_id": round.Reply.ID}
	err = sendEvent(c, "meta", meta)
	reply := &round.Reply
	if reply.Status == "completed" {
		if err == nil {
			_ = sendEvent(c, "done", gin.H{"message": reply})
		}
		return
	}

	// Finalize outside the cancelled HTTP context, before telling another client it may retry.
	reply.State = "thinking"
	finished := false
	defer func() {
		if finished {
			return
		}
		finalCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 4*time.Second)
		defer cancel()
		reply.Status = "failed"
		if dbErr := repository.FinishReply(finalCtx, api.db, userID, *reply, nil); dbErr != nil {
			_ = c.Error(dbErr)
		}
		code, message := "reply_failed", "本轮回答中断，请重试。"
		var upstream *provider.Error
		if errors.As(err, &upstream) {
			code, message = upstream.Code, upstream.Message
		}
		_ = sendEvent(c, "error", gin.H{"code": code, "message": message})
	}()
	if err != nil {
		return
	}
	if err = sendEvent(c, "state", gin.H{"companion_state": reply.State}); err != nil {
		return
	}
	var memory *repository.ChatMemory
	memory, err = api.teach(c, userID, conversationID, input.Content, reply)
	if err != nil {
		return
	}
	reply.Status = "completed"
	if err = repository.FinishReply(ctx, api.db, userID, *reply, memory); err != nil {
		return
	}
	finished = true
	_ = sendEvent(c, "done", gin.H{"message": reply})
}

func (api chatAPI) teach(c *gin.Context, userID, conversationID, input string, reply *repository.ChatMessage) (*repository.ChatMemory, error) {
	ctx := c.Request.Context()
	setState := func(state string) error {
		reply.State = state
		return sendEvent(c, "state", gin.H{"companion_state": state})
	}
	lesson, history, err := repository.LessonContext(ctx, api.db, userID, conversationID, reply.RequestID)
	if err != nil {
		return nil, err
	}
	quiz := lesson.Excerpt != nil
	evidence := lesson.FeedbackMaterial != nil
	if !quiz && !evidence && wantsRest(input) {
		if err := setState("sleepy"); err != nil {
			return nil, err
		}
		reply.Content = "今天就学到这里吧。你的进度已经保留，下次打开时，我们从刚才的阶段继续。"
		return nil, sendEvent(c, "delta", gin.H{"text": reply.Content})
	}

	var memory *repository.ChatMemory
	if !quiz && !evidence {
		memory = learningMemory(input, lesson.Stage)
	}
	encouraging := !quiz && !evidence && trouble(input)
	if encouraging {
		if err = setState("encouraging"); err != nil {
			return nil, err
		}
	}
	intent := lessonSourceIntent(input)
	search := !quiz && !evidence && !intent.skip && (intent.explicit || (lesson.Conclusion == nil && !encouraging && memory == nil && needsSources(input, len(history) > 0)))
	var sources []provider.Source
	if search {
		query := lessonSearchQuery(lesson, input)
		sources, err = api.teacher.SearchSources(ctx, provider.SourceSearchOptions{
			Query: query, ZhihuOnly: intent.zhihuOnly, IncludeWeb: intent.includeWeb,
			RankByRelevance: true, PreferOfficial: intent.official,
			KnowledgeTopic: strings.TrimSpace(lesson.Goal + " " + lesson.Stage),
		})
		if err != nil {
			if intent.explicit || ctx.Err() != nil || !temporarySearchFailure(err) {
				return nil, err
			}
			reply.SourceStatus = "unavailable"
			sources = nil
		}
	} else if evidence {
		sources = lesson.FeedbackSources
	} else if quiz {
		for _, citation := range lesson.Excerpt.Citations {
			sources = append(sources, citation.Source)
		}
	} else if !intent.skip && lesson.Conclusion != nil {
		for _, citation := range lesson.Conclusion.Citations {
			sources = append(sources, citation.Source)
		}
	}
	if search || len(sources) > 0 {
		if sources == nil {
			sources = []provider.Source{}
		}
		if len(sources) > 0 {
			if err = repository.SaveChatSources(ctx, api.db, reply.ID, sources); err != nil {
				return nil, err
			}
		}
		reply.Sources = sources
		frame := gin.H{"sources": sources}
		if reply.SourceStatus != "" {
			frame["source_status"] = reply.SourceStatus
		}
		if err = sendEvent(c, "sources", frame); err != nil {
			return nil, err
		}
		if len(sources) > 0 && !encouraging {
			if err = setState("curious"); err != nil {
				return nil, err
			}
		}
	}
	turns := teachingPrompt(lesson, reply.Sources, history, input)
	if reply.SourceStatus == "unavailable" {
		turns[0].Content += "本轮知乎参考资料暂不可用。可以用通用知识继续讲解，明确区分通用解释与已经核验过的材料。本轮没有可引用的资料编号或链接。"
	}
	var draft strings.Builder
	lastCheckpoint := time.Now()
	err = api.teacher.Teach(ctx, turns, func(text string) error {
		if draft.Len()+len(text) > 256<<10 {
			return errors.New("reply exceeded size limit")
		}
		draft.WriteString(text)
		reply.Content = draft.String()
		if time.Since(lastCheckpoint) >= time.Second {
			_, err := api.db.ExecContext(ctx, "UPDATE messages SET content=?,companion_state=? WHERE id=? AND status='streaming'", reply.Content, reply.State, reply.ID)
			if err != nil {
				return err
			}
			lastCheckpoint = time.Now()
		}
		if err := sendEvent(c, "delta", gin.H{"text": text}); err != nil {
			return err
		}
		if reply.State != "encouraging" && strings.HasPrefix(reply.Content, "我们换个角度") {
			return setState("encouraging")
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(reply.Content) == "" {
		return nil, errors.New("empty model reply")
	}
	if reply.State == "thinking" {
		err = setState("idle")
	}
	return memory, err
}

func temporarySearchFailure(err error) bool {
	var problem *provider.Error
	if !errors.As(err, &problem) {
		return false
	}
	switch problem.Code {
	case "zhihu_unavailable", "zhihu_rate_limited", "zhihu_quota_exhausted":
		return true
	default:
		return false
	}
}
