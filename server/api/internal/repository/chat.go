package repository

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"kanshan.local/api/internal/provider"
)

type ChatMessage struct {
	ID               string            `json:"id"`
	RequestID        string            `json:"request_id"`
	StepID           string            `json:"step_id,omitempty"`
	IsBranch         bool              `json:"is_branch,omitempty"`
	ReplyToID        string            `json:"reply_to_id,omitempty"`
	ConclusionID     string            `json:"conclusion_id,omitempty"`
	ConclusionStatus string            `json:"conclusion_status,omitempty"`
	ExcerptID        string            `json:"excerpt_id,omitempty"`
	EvidenceForID    string            `json:"evidence_for_id,omitempty"`
	LearningResult   *LearningResult   `json:"learning_result,omitempty"`
	Role             string            `json:"role"`
	Content          string            `json:"content"`
	Status           string            `json:"status"`
	State            string            `json:"companion_state,omitempty"`
	Sources          []provider.Source `json:"sources"`
	SourceStatus     string            `json:"source_status,omitempty"`
	CreatedAt        string            `json:"created_at"`
}

type ChatRound struct {
	UserMessageID string
	Reply         ChatMessage
}

type ReplyContext struct {
	ReplyToID     string
	ConclusionID  string
	ExcerptID     string
	EvidenceForID string
}

var ErrReplyBusy = errors.New("conversation has a pending reply")
var ErrReplyConflict = errors.New("message key belongs to another input")
var ErrReplyReference = errors.New("referenced reply is unavailable")
var ErrReplyConclusion = errors.New("selected stage conclusion is unavailable")
var ErrReplyExcerpt = errors.New("selected quiz excerpt is unavailable")

// Called once before accepting requests in the single-writer service.
func RecoverInterrupted(ctx context.Context, db *sql.DB) error {
	_, err := db.ExecContext(ctx, "UPDATE messages SET status='failed' WHERE status='streaming'")
	return err
}

func chatGoal(ctx context.Context, tx *sql.Tx, userID, conversationID string) (string, error) {
	var goalID string
	err := tx.QueryRowContext(ctx, "SELECT goal_id FROM conversations WHERE user_id=? AND id=?", userID, conversationID).Scan(&goalID)
	return goalID, err
}

// Reading messages and sources in one query keeps their state consistent at the point of the snapshot.
func readMessages(ctx context.Context, tx *sql.Tx, conversationID, key string) ([]ChatMessage, error) {
	query := `SELECT m.id,m.request_id,COALESCE(m.step_id,''),step.branch_parent_id IS NOT NULL,COALESCE(m.reply_to_id,''),m.role,m.content,m.status,COALESCE(m.companion_state,''),
		strftime('%Y-%m-%dT%H:%M:%SZ',m.created_at),COALESCE(m.source_status,''),
		COALESCE(json_extract(m.conclusion_context,'$.id'),''),COALESCE(json_extract(m.conclusion_context,'$.conclusion.status'),''),
		COALESCE(json_extract(m.excerpt_context,'$.id'),''),COALESCE(m.evidence_for_id,''),COALESCE(r.summary,''),
		s.id,s.title,s.excerpt,s.url,s.knowledge_base
		FROM messages m LEFT JOIN learning_steps step ON step.id=m.step_id
		LEFT JOIN learning_result_details r ON r.question_id=m.id
		LEFT JOIN source_refs s ON s.message_id=m.id WHERE m.conversation_id=?`
	args := []any{conversationID}
	if key != "" {
		query += " AND m.request_id=?"
		args = append(args, key)
	}
	rows, err := tx.QueryContext(ctx, query+" ORDER BY m.sequence,s.rowid", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []ChatMessage{}
	for rows.Next() {
		var m ChatMessage
		var learningResult string
		var id, title, excerpt, link, knowledgeBase sql.NullString
		err = rows.Scan(&m.ID, &m.RequestID, &m.StepID, &m.IsBranch, &m.ReplyToID, &m.Role, &m.Content, &m.Status, &m.State, &m.CreatedAt,
			&m.SourceStatus, &m.ConclusionID, &m.ConclusionStatus, &m.ExcerptID, &m.EvidenceForID, &learningResult, &id, &title, &excerpt, &link, &knowledgeBase)
		if err != nil {
			return nil, err
		}
		if len(result) == 0 || result[len(result)-1].ID != m.ID {
			if learningResult != "" {
				if err := json.Unmarshal([]byte(learningResult), &m.LearningResult); err != nil {
					return nil, err
				}
			}
			m.Sources = []provider.Source{}
			result = append(result, m)
		}
		if id.Valid {
			last := &result[len(result)-1]
			last.Sources = append(last.Sources, provider.Source{
				ID: id.String, Title: title.String, Excerpt: excerpt.String, URL: link.String, Provider: "zhihu", KnowledgeBase: knowledgeBase.String,
			})
		}
	}
	return result, rows.Err()
}

func ChatHistory(ctx context.Context, db *sql.DB, userID, conversationID string) ([]ChatMessage, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if _, err = chatGoal(ctx, tx, userID, conversationID); err != nil {
		return nil, err
	}
	return readMessages(ctx, tx, conversationID, "")
}

func replyStep(ctx context.Context, tx *sql.Tx, goalID, requested string) (string, error) {
	var id string
	if requested != "" {
		err := tx.QueryRowContext(ctx, "SELECT id FROM learning_steps WHERE goal_id=? AND id=?", goalID, requested).Scan(&id)
		return id, err
	}
	err := tx.QueryRowContext(ctx, `SELECT COALESCE((SELECT s.id FROM learning_goals g
		JOIN path_version_steps p ON p.goal_id=g.id AND p.version=g.path_version
		JOIN learning_steps s ON s.id=p.step_id LEFT JOIN learning_records r ON r.step_id=s.id
		WHERE g.id=? AND r.step_id IS NULL ORDER BY p.position LIMIT 1),'')`, goalID).Scan(&id)
	return id, err
}

func StartReply(ctx context.Context, db *sql.DB, userID, conversationID, key, content, stepID string) (ChatRound, error) {
	return StartReplyWithContext(ctx, db, userID, conversationID, key, content, stepID, ReplyContext{})
}

func StartReplyWithContext(ctx context.Context, db *sql.DB, userID, conversationID, key, content, stepID string, related ReplyContext) (round ChatRound, err error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return round, err
	}
	defer tx.Rollback()
	goalID, err := chatGoal(ctx, tx, userID, conversationID)
	if err != nil {
		return round, err
	}
	existing, err := readMessages(ctx, tx, conversationID, key)
	if err != nil {
		return round, err
	}
	if len(existing) > 0 {
		if len(existing) != 2 || existing[0].Role != "user" || existing[1].Role != "assistant" {
			return round, errors.New("incomplete message pair")
		}
		if existing[0].Content != content || existing[0].ReplyToID != related.ReplyToID ||
			existing[0].ConclusionID != related.ConclusionID || existing[0].ExcerptID != related.ExcerptID || existing[0].EvidenceForID != related.EvidenceForID ||
			(stepID != "" && stepID != existing[0].StepID) {
			return round, ErrReplyConflict
		}
		round = ChatRound{UserMessageID: existing[0].ID, Reply: existing[1]}
		if round.Reply.Status == "completed" {
			return round, nil
		}
	}
	var busy bool
	err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM messages WHERE conversation_id=? AND status='streaming')", conversationID).Scan(&busy)
	if err != nil {
		return round, err
	}
	if busy {
		return round, ErrReplyBusy
	}
	if len(existing) == 0 {
		stepID, err = replyStep(ctx, tx, goalID, stepID)
		if err != nil {
			return round, err
		}
		var isBranch bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM learning_steps WHERE id=? AND branch_parent_id IS NOT NULL)`, stepID).Scan(&isBranch); err != nil {
			return round, err
		}
		if related.ReplyToID != "" {
			var id string
			err = tx.QueryRowContext(ctx, `SELECT m.id FROM messages m LEFT JOIN learning_steps s ON s.id=m.step_id
				WHERE m.id=? AND m.conversation_id=? AND m.role='assistant' AND m.status='completed'
				AND (m.step_id=? OR (NOT ? AND s.branch_parent_id IS NULL))`, related.ReplyToID, conversationID, stepID, isBranch).Scan(&id)
			if errors.Is(err, sql.ErrNoRows) {
				return round, ErrReplyReference
			}
			if err != nil {
				return round, err
			}
		}
		var conclusionContext, excerptContext string
		if related.EvidenceForID != "" {
			if _, err := readLearningResultTarget(ctx, tx, conversationID, stepID, related.EvidenceForID); err != nil {
				return round, err
			}
		}
		if related.ConclusionID != "" {
			conclusionContext, err = replyNoteSnapshot(ctx, tx, stepID, related.ConclusionID, true)
		} else if related.ExcerptID != "" {
			excerptContext, err = replyNoteSnapshot(ctx, tx, stepID, related.ExcerptID, false)
		}
		if err != nil {
			return round, err
		}
		round.UserMessageID = rand.Text()
		round.Reply = ChatMessage{ID: rand.Text(), RequestID: key, StepID: stepID, IsBranch: isBranch, Role: "assistant", CreatedAt: time.Now().UTC().Format(time.RFC3339)}
		_, err = tx.ExecContext(ctx, `INSERT INTO messages(id,conversation_id,request_id,step_id,role,content,status,created_at,reply_to_id,conclusion_context,excerpt_context,evidence_for_id) VALUES
		(?,?,?,NULLIF(?,''),'user',?,'completed',?,NULLIF(?,''),NULLIF(?,''),NULLIF(?,''),NULLIF(?,'')),(?,?,?,NULLIF(?,''),'assistant','','streaming',?,NULL,NULL,NULL,NULL)`,
			round.UserMessageID, conversationID, key, stepID, content, round.Reply.CreatedAt, related.ReplyToID, conclusionContext, excerptContext, related.EvidenceForID,
			round.Reply.ID, conversationID, key, stepID, round.Reply.CreatedAt)
	} else {
		// Messages from before migration 003 did not record a stage. Bind the first retry.
		if round.Reply.StepID == "" {
			round.Reply.StepID, err = replyStep(ctx, tx, goalID, "")
			if err != nil {
				return round, err
			}
			if _, err = tx.ExecContext(ctx, "UPDATE messages SET step_id=NULLIF(?,'') WHERE conversation_id=? AND request_id=?", round.Reply.StepID, conversationID, key); err != nil {
				return round, err
			}
		}
		if _, err = tx.ExecContext(ctx, "DELETE FROM source_refs WHERE message_id=?", round.Reply.ID); err != nil {
			return round, err
		}
		_, err = tx.ExecContext(ctx, "UPDATE messages SET content='',status='streaming',companion_state=NULL,source_status=NULL WHERE id=?", round.Reply.ID)
	}
	if err != nil {
		return round, err
	}
	round.Reply.Status = "streaming"
	round.Reply.Content = ""
	round.Reply.State = ""
	round.Reply.Sources = []provider.Source{}
	round.Reply.SourceStatus = ""
	return round, tx.Commit()
}

func replyNoteSnapshot(ctx context.Context, tx *sql.Tx, stepID, id string, conclusion bool) (string, error) {
	item, err := scanNoteExcerpt(tx.QueryRowContext(ctx, `SELECT e.id,CASE WHEN r.status='resolved'
		THEN json_set(e.snapshot,'$.conclusion.status','resolved') ELSE e.snapshot END
		FROM learning_note_excerpts e JOIN learning_steps s ON s.id=e.step_id
		LEFT JOIN learning_results r ON r.conclusion_id=e.id WHERE e.id=? AND e.step_id=? AND (NOT ? OR s.branch_parent_id IS NULL)`, id, stepID, conclusion))
	if errors.Is(err, sql.ErrNoRows) || (err == nil && (item.Conclusion != nil) != conclusion) {
		if conclusion {
			return "", ErrReplyConclusion
		}
		return "", ErrReplyExcerpt
	}
	if err != nil {
		return "", err
	}
	snapshot, err := json.Marshal(item)
	return string(snapshot), err
}

func SaveChatSources(ctx context.Context, db *sql.DB, messageID string, sources []provider.Source) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for i := range sources {
		source := &sources[i]
		// A source can appear in several answers. Its persisted ID identifies this citation.
		source.ID = rand.Text()
		_, err = tx.ExecContext(ctx, "INSERT INTO source_refs(id,message_id,title,excerpt,url,knowledge_base) VALUES(?,?,?,?,?,?)",
			source.ID, messageID, source.Title, source.Excerpt, source.URL, source.KnowledgeBase)
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}

type ChatMemory struct{ Kind, Key, Content string }

func FinishReply(ctx context.Context, db *sql.DB, userID string, reply ChatMessage, memory *ChatMemory) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `UPDATE messages SET content=?,status=?,companion_state=?,source_status=NULLIF(?,'') WHERE id=? AND status='streaming'
		AND EXISTS (SELECT 1 FROM conversations c WHERE c.id=messages.conversation_id AND c.user_id=?)`, reply.Content, reply.Status, reply.State, reply.SourceStatus, reply.ID, userID)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return errors.New("reply is no longer pending")
	}
	if memory != nil && reply.Status == "completed" {
		if memory.Kind == "learning" {
			err = saveLearningReviewMemory(ctx, tx, userID, reply.ID, memory.Content)
		} else {
			_, err = tx.ExecContext(ctx, `INSERT INTO memories(id,user_id,kind,key,content)
			SELECT ?,u.id,?,?,? FROM users u JOIN conversations c ON c.user_id=u.id
			JOIN messages m ON m.conversation_id=c.id WHERE m.id=? AND u.id=? AND m.sequence>u.context_after_sequence
			ON CONFLICT(user_id,kind,key) DO UPDATE SET content=excluded.content,updated_at=CURRENT_TIMESTAMP`, rand.Text(), memory.Kind, memory.Key, memory.Content, reply.ID, userID)
		}
		if err != nil {
			return err
		}
	}
	if reply.Status == "completed" && reply.State == "sleepy" {
		if err := markCompanionResting(ctx, tx, userID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

type Lesson struct {
	Goal             string            `json:"goal"`
	Stage            string            `json:"current_stage"`
	Task             string            `json:"task"`
	Memories         []string          `json:"memories,omitempty"`
	SelectedReply    string            `json:"selected_reply,omitempty"`
	ParentTopic      string            `json:"parent_topic,omitempty"`
	BranchContext    string            `json:"branch_context,omitempty"`
	SelectedQuestion string            `json:"-"`
	RecentQuestions  []string          `json:"-"`
	Conclusion       *NoteExcerpt      `json:"-"`
	Excerpt          *NoteExcerpt      `json:"-"`
	FeedbackMaterial *NoteExcerpt      `json:"-"`
	FeedbackSources  []provider.Source `json:"-"`
}

func LessonContext(ctx context.Context, db *sql.DB, userID, conversationID, requestID string) (Lesson, []provider.Turn, error) {
	var lesson Lesson
	var stepID string
	var conclusionContext, excerptContext, evidenceForID, feedbackContext string
	var isBranch bool
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return lesson, nil, err
	}
	defer tx.Rollback()
	err = tx.QueryRowContext(ctx, `SELECT g.input,COALESCE(substr(s.title,1,800),''),COALESCE(substr(s.description,1,2000),''),COALESCE(s.id,''),
	COALESCE(target.content,''),s.branch_parent_id IS NOT NULL,COALESCE(substr(parent.title,1,400),''),COALESCE(substr(origin_reply.content,1,2000),''),
	COALESCE(substr(target_question.content,1,400),''),COALESCE(m.conclusion_context,''),COALESCE(m.excerpt_context,''),
	COALESCE(m.evidence_for_id,''),CASE WHEN m.evidence_for_id IS NULL THEN ''
		ELSE COALESCE(target_question.excerpt_context,target_question.conclusion_context,'') END
	FROM conversations c JOIN learning_goals g ON g.id=c.goal_id
	JOIN users u ON u.id=c.user_id
	JOIN messages m ON m.conversation_id=c.id AND m.request_id=? AND m.role='user'
	LEFT JOIN learning_steps s ON s.id=m.step_id AND s.goal_id=g.id
	LEFT JOIN learning_steps parent ON parent.id=s.branch_parent_id AND parent.goal_id=g.id
	LEFT JOIN messages target ON target.id=COALESCE(m.evidence_for_id,m.reply_to_id) AND target.conversation_id=c.id AND target.role='assistant' AND target.status='completed'
	LEFT JOIN messages target_question ON target_question.conversation_id=c.id AND target_question.request_id=target.request_id
		AND target_question.role='user' AND (m.evidence_for_id IS NOT NULL OR target_question.sequence>u.context_after_sequence)
	LEFT JOIN messages origin ON origin.id=s.branch_source_id AND origin.conversation_id=c.id AND origin.sequence>u.context_after_sequence
	LEFT JOIN messages origin_reply ON origin_reply.conversation_id=c.id AND origin_reply.request_id=origin.request_id
		AND origin_reply.role='assistant' AND origin_reply.status='completed'
	WHERE c.id=? AND c.user_id=?`, requestID, conversationID, userID).
		Scan(&lesson.Goal, &lesson.Stage, &lesson.Task, &stepID, &lesson.SelectedReply, &isBranch, &lesson.ParentTopic, &lesson.BranchContext,
			&lesson.SelectedQuestion, &conclusionContext, &excerptContext, &evidenceForID, &feedbackContext)
	if err != nil {
		return lesson, nil, err
	}
	if conclusionContext != "" {
		if err := json.Unmarshal([]byte(conclusionContext), &lesson.Conclusion); err != nil {
			return lesson, nil, err
		}
	}
	if excerptContext != "" {
		if err := json.Unmarshal([]byte(excerptContext), &lesson.Excerpt); err != nil {
			return lesson, nil, err
		}
	}
	if evidenceForID != "" {
		if err := json.Unmarshal([]byte(feedbackContext), &lesson.FeedbackMaterial); err != nil {
			return lesson, nil, err
		}
		lesson.FeedbackSources, err = noteMessageSources(ctx, tx, evidenceForID)
		if err != nil {
			return lesson, nil, err
		}
	}
	rows, err := tx.QueryContext(ctx, `SELECT m.content FROM memories m LEFT JOIN review_tasks r ON r.memory_id=m.id
		WHERE m.user_id=? AND (m.kind='preference' OR r.memory_id IS NULL OR (r.step_id=? AND r.status<>'mastered'))
		ORDER BY m.updated_at DESC,m.rowid DESC LIMIT 12`, userID, stepID)
	if err != nil {
		return lesson, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var content string
		if err = rows.Scan(&content); err != nil {
			return lesson, nil, err
		}
		lesson.Memories = append(lesson.Memories, content)
	}
	if err = rows.Err(); err != nil {
		return lesson, nil, err
	}
	// Only complete pairs preceding this request are suitable as teaching history.
	rows, err = tx.QueryContext(ctx, `SELECT role,content,stage FROM (SELECT m.role,substr(m.content,1,2000) content,m.sequence,COALESCE(m.step_id,'') stage
		FROM messages m LEFT JOIN learning_steps s ON s.id=m.step_id
		WHERE m.conversation_id=? AND ((? AND m.step_id=?) OR (NOT ? AND s.branch_parent_id IS NULL))
		AND m.status='completed' AND m.sequence>(SELECT context_after_sequence FROM users WHERE id=?) AND m.sequence<(
		SELECT sequence FROM messages WHERE conversation_id=m.conversation_id AND request_id=? AND role='user')
		AND EXISTS(SELECT 1 FROM messages a WHERE a.conversation_id=m.conversation_id AND a.request_id=m.request_id
		AND a.role='assistant' AND a.status='completed') ORDER BY m.sequence DESC LIMIT 12) ORDER BY sequence`, conversationID, isBranch, stepID, isBranch, userID, requestID)
	if err != nil {
		return lesson, nil, err
	}
	defer rows.Close()
	var history []provider.Turn
	for rows.Next() {
		var m provider.Turn
		var historyStep string
		if err = rows.Scan(&m.Role, &m.Content, &historyStep); err != nil {
			return lesson, nil, err
		}
		if historyStep == stepID && m.Role == "user" {
			lesson.RecentQuestions = append(lesson.RecentQuestions, m.Content)
		}
		history = append(history, m)
	}
	return lesson, history, rows.Err()
}
