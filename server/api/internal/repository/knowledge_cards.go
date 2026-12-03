package repository

import (
	"context"
	"crypto/rand"
	"database/sql"
	"strings"

	"kanshan.local/api/internal/provider"
)

type KnowledgeCardSummary struct {
	ID        string `json:"id"`
	MessageID string `json:"message_id"`
	GoalID    string `json:"goal_id"`
	StepID    string `json:"step_id,omitempty"`
	Title     string `json:"title"`
	Excerpt   string `json:"excerpt"`
	CreatedAt string `json:"created_at"`
}

type KnowledgeCard struct {
	KnowledgeCardSummary
	Content string            `json:"content"`
	Sources []provider.Source `json:"sources"`
}

const knowledgeCardColumns = `k.id,k.message_id,c.goal_id,COALESCE(m.step_id,''),k.title,
	substr(m.content,1,160),strftime('%Y-%m-%dT%H:%M:%SZ',k.created_at)`

const knowledgeCardJoins = ` FROM knowledge_cards k
	JOIN messages m ON m.id=k.message_id
	JOIN conversations c ON c.id=m.conversation_id`

type knowledgeCardReader interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func SaveKnowledgeCard(ctx context.Context, db *sql.DB, userID, messageID string) (KnowledgeCard, error) {
	var card KnowledgeCard
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return card, err
	}
	defer tx.Rollback()

	var title, content string
	err = tx.QueryRowContext(ctx, `SELECT COALESCE(NULLIF(trim(s.title),''),g.input),m.content
		FROM messages m JOIN conversations c ON c.id=m.conversation_id
		JOIN learning_goals g ON g.id=c.goal_id AND g.user_id=c.user_id
		LEFT JOIN learning_steps s ON s.id=m.step_id AND s.goal_id=g.id
		WHERE m.id=? AND c.user_id=? AND m.role='assistant' AND m.status='completed'
		AND (m.step_id IS NULL OR s.id IS NOT NULL)`, messageID, userID).Scan(&title, &content)
	if err != nil {
		return card, err
	}
	if strings.TrimSpace(content) == "" {
		return card, sql.ErrNoRows
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO knowledge_cards(id,message_id,title) VALUES(?,?,?)
		ON CONFLICT(message_id) DO NOTHING`, rand.Text(), messageID, title)
	if err != nil {
		return card, err
	}
	var cardID string
	if err = tx.QueryRowContext(ctx, "SELECT id FROM knowledge_cards WHERE message_id=?", messageID).Scan(&cardID); err != nil {
		return card, err
	}
	card, err = readKnowledgeCard(ctx, tx, userID, cardID)
	if err != nil {
		return card, err
	}
	return card, tx.Commit()
}

func ListKnowledgeCards(ctx context.Context, db *sql.DB, userID, goalID string) ([]KnowledgeCardSummary, error) {
	query := "SELECT " + knowledgeCardColumns + knowledgeCardJoins + " WHERE c.user_id=?"
	args := []any{userID}
	if goalID != "" {
		query += " AND c.goal_id=?"
		args = append(args, goalID)
	}
	rows, err := db.QueryContext(ctx, query+" ORDER BY k.created_at DESC,k.rowid DESC", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cards := []KnowledgeCardSummary{}
	for rows.Next() {
		var card KnowledgeCardSummary
		if err := rows.Scan(&card.ID, &card.MessageID, &card.GoalID, &card.StepID, &card.Title, &card.Excerpt, &card.CreatedAt); err != nil {
			return nil, err
		}
		cards = append(cards, card)
	}
	return cards, rows.Err()
}

func ReadKnowledgeCard(ctx context.Context, db *sql.DB, userID, cardID string) (KnowledgeCard, error) {
	return readKnowledgeCard(ctx, db, userID, cardID)
}

func readKnowledgeCard(ctx context.Context, reader knowledgeCardReader, userID, cardID string) (KnowledgeCard, error) {
	card := KnowledgeCard{Sources: []provider.Source{}}
	rows, err := reader.QueryContext(ctx, "SELECT "+knowledgeCardColumns+`,m.content,s.id,s.title,s.excerpt,s.url,s.knowledge_base`+
		knowledgeCardJoins+` LEFT JOIN source_refs s ON s.message_id=m.id
		WHERE k.id=? AND c.user_id=? ORDER BY s.rowid`, cardID, userID)
	if err != nil {
		return card, err
	}
	defer rows.Close()
	found := false
	for rows.Next() {
		var id, title, excerpt, link, knowledgeBase sql.NullString
		if err := rows.Scan(&card.ID, &card.MessageID, &card.GoalID, &card.StepID, &card.Title, &card.Excerpt, &card.CreatedAt,
			&card.Content, &id, &title, &excerpt, &link, &knowledgeBase); err != nil {
			return card, err
		}
		found = true
		if id.Valid {
			card.Sources = append(card.Sources, provider.Source{
				ID: id.String, Title: title.String, Excerpt: excerpt.String, URL: link.String, Provider: "zhihu", KnowledgeBase: knowledgeBase.String,
			})
		}
	}
	if err := rows.Err(); err != nil {
		return card, err
	}
	if !found {
		return card, sql.ErrNoRows
	}
	return card, nil
}

func DeleteKnowledgeCard(ctx context.Context, db *sql.DB, userID, cardID string) error {
	_, err := db.ExecContext(ctx, `DELETE FROM knowledge_cards WHERE id=? AND EXISTS (
		SELECT 1 FROM messages m JOIN conversations c ON c.id=m.conversation_id
		WHERE m.id=knowledge_cards.message_id AND c.user_id=?)`, cardID, userID)
	return err
}
