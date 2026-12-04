package repository

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"

	"kanshan.local/api/internal/provider"
)

const maxNoteExcerpts = 100

var (
	ErrNoteConflict     = errors.New("note has another revision")
	ErrNoteSelection    = errors.New("note excerpt is not in its original content or uses an unknown citation")
	ErrNoteExcerptLimit = errors.New("note excerpt limit reached")
)

var noteLineEndings = strings.NewReplacer("\r\n", "\n", "\r", "\n")

type NoteEdit struct {
	Content  string `json:"content"`
	Revision int64  `json:"revision"`
}

type LearningNote struct {
	NoteEdit
	Excerpts []NoteExcerpt `json:"excerpts"`
}

type NoteOrigin struct {
	Kind          string `json:"kind"`
	Title         string `json:"title"`
	NodeID        string `json:"node_id,omitempty"`
	RootID        string `json:"root_id,omitempty"`
	MessageID     string `json:"message_id,omitempty"`
	MessageNodeID string `json:"message_node_id,omitempty"`
	CardID        string `json:"card_id,omitempty"`
	ExcerptID     string `json:"excerpt_id,omitempty"`
}

type NoteCitation struct {
	Number int             `json:"number"`
	Source provider.Source `json:"source"`
}

type NoteExcerpt struct {
	ID         string                      `json:"id,omitempty"`
	Text       string                      `json:"text"`
	Origin     NoteOrigin                  `json:"origin"`
	Citations  []NoteCitation              `json:"citations"`
	Conclusion *provider.ConclusionDetails `json:"conclusion,omitempty"`
	Result     *LearningResult             `json:"result,omitempty"`
}

type NoteSelection struct {
	Text            string `json:"text"`
	CitationNumbers []int  `json:"citation_numbers"`
}

type noteNode struct {
	ID, Title, RootID string
}

// All note access starts with an owned learning node. Historical path nodes
// retain the same identity. The recursive lookup resolves nested branches.
func readNoteNode(ctx context.Context, tx *sql.Tx, userID, goalID, nodeID string) (noteNode, error) {
	var node noteNode
	err := tx.QueryRowContext(ctx, `WITH RECURSIVE chain(id,title,parent) AS (
		SELECT s.id,s.title,s.branch_parent_id FROM learning_steps s JOIN learning_goals g ON g.id=s.goal_id
		WHERE g.user_id=? AND g.id=? AND s.id=?
		UNION SELECT s.id,s.title,s.branch_parent_id FROM learning_steps s JOIN chain c ON s.id=c.parent WHERE s.goal_id=?
	) SELECT first.id,first.title,root.id FROM chain first CROSS JOIN chain root WHERE first.id=? AND root.parent IS NULL`,
		userID, goalID, nodeID, goalID, nodeID).Scan(&node.ID, &node.Title, &node.RootID)
	return node, err
}

func readNoteEdit(ctx context.Context, tx *sql.Tx, nodeID string) (NoteEdit, error) {
	var note NoteEdit
	err := tx.QueryRowContext(ctx, "SELECT content, revision FROM learning_notes WHERE step_id=?", nodeID).Scan(&note.Content, &note.Revision)
	if errors.Is(err, sql.ErrNoRows) {
		return note, nil
	}
	return note, err
}

// Resolve a conclusion's original question separately from its source branch.
// This also repairs the links of existing entries while preserving their deduplication keys.
const noteExcerptWithOrigin = `SELECT e.id,json_patch(
	CASE WHEN question.id IS NULL THEN e.snapshot ELSE
		json_set(e.snapshot,'$.origin.message_id',question.id,'$.origin.message_node_id',question.step_id) END,
	CASE WHEN r.summary IS NULL THEN '{}' WHEN r.conclusion_id IS NOT NULL AND r.status='resolved'
		THEN json_object('result',json(r.summary),'conclusion',json_object('status','resolved'))
		ELSE json_object('result',json(r.summary)) END)
	FROM learning_note_excerpts e
	LEFT JOIN learning_steps branch ON json_type(e.snapshot,'$.conclusion')='object'
		AND branch.id=json_extract(e.snapshot,'$.origin.node_id') AND branch.goal_id=?
	LEFT JOIN messages question ON question.id=branch.branch_source_id
		AND question.step_id=branch.branch_parent_id AND question.role='user'
	LEFT JOIN learning_result_details r ON r.target_id=COALESCE(
		(SELECT quiz.target_id FROM learning_result_details quiz WHERE quiz.excerpt_id=e.id
		ORDER BY quiz.question_sequence DESC LIMIT 1),e.id)`

func ReadLearningNote(ctx context.Context, db *sql.DB, userID, goalID, nodeID string) (LearningNote, error) {
	var note LearningNote
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return note, err
	}
	defer tx.Rollback()
	if _, err = readNoteNode(ctx, tx, userID, goalID, nodeID); err != nil {
		return note, err
	}
	note.NoteEdit, err = readNoteEdit(ctx, tx, nodeID)
	if err != nil {
		return note, err
	}
	rows, err := tx.QueryContext(ctx, noteExcerptWithOrigin+" WHERE e.step_id=? ORDER BY e.rowid", goalID, nodeID)
	if err != nil {
		return note, err
	}
	defer rows.Close()
	note.Excerpts = []NoteExcerpt{}
	for rows.Next() {
		item, err := scanNoteExcerpt(rows)
		if err != nil {
			return note, err
		}
		note.Excerpts = append(note.Excerpts, item)
	}
	return note, rows.Err()
}

func DeleteLearningNoteExcerpt(ctx context.Context, db *sql.DB, userID, goalID, nodeID, excerptID string) error {
	_, err := db.ExecContext(ctx, `DELETE FROM learning_note_excerpts WHERE id=? AND step_id=?
		AND EXISTS (SELECT 1 FROM learning_steps s JOIN learning_goals g ON g.id=s.goal_id
			WHERE s.id=learning_note_excerpts.step_id AND g.id=? AND g.user_id=?)`,
		excerptID, nodeID, goalID, userID)
	return err
}

func SaveLearningNote(ctx context.Context, db *sql.DB, userID, goalID, nodeID string, edit NoteEdit) (NoteEdit, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return NoteEdit{}, err
	}
	defer tx.Rollback()
	if _, err = readNoteNode(ctx, tx, userID, goalID, nodeID); err != nil {
		return NoteEdit{}, err
	}
	saved, err := readNoteEdit(ctx, tx, nodeID)
	if err != nil || saved.Content == edit.Content {
		return saved, err
	}
	if saved.Revision != edit.Revision {
		return NoteEdit{}, ErrNoteConflict
	}
	edit.Revision++
	_, err = tx.ExecContext(ctx, `INSERT INTO learning_notes(step_id,content,revision) VALUES(?,?,?)
		ON CONFLICT(step_id) DO UPDATE SET content=excluded.content,revision=excluded.revision`, nodeID, edit.Content, edit.Revision)
	if err != nil {
		return NoteEdit{}, err
	}
	return edit, tx.Commit()
}

func AddLearningNoteExcerpt(ctx context.Context, db *sql.DB, userID, goalID, nodeID, kind, originID string, selection NoteSelection) (NoteExcerpt, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return NoteExcerpt{}, err
	}
	defer tx.Rollback()
	if _, err = readNoteNode(ctx, tx, userID, goalID, nodeID); err != nil {
		return NoteExcerpt{}, err
	}
	origin := NoteOrigin{Kind: kind}
	var content string
	var sources []provider.Source
	switch kind {
	case "card":
		card, err := readKnowledgeCard(ctx, tx, userID, originID)
		if err != nil {
			return NoteExcerpt{}, err
		}
		if card.GoalID != goalID {
			return NoteExcerpt{}, sql.ErrNoRows
		}
		origin.Title, origin.NodeID, origin.MessageID, origin.CardID = card.Title, card.StepID, card.MessageID, card.ID
		content, sources = card.Content, card.Sources
	case "message":
		var role string
		err = tx.QueryRowContext(ctx, `SELECT m.content,COALESCE(m.step_id,''),m.role FROM messages m
			JOIN conversations c ON c.id=m.conversation_id
			WHERE c.user_id=? AND c.goal_id=? AND m.id=? AND m.status='completed'`,
			userID, goalID, originID).Scan(&content, &origin.NodeID, &role)
		if err != nil {
			return NoteExcerpt{}, err
		}
		origin.MessageID, origin.Title = originID, "看山的回复"
		if role == "user" {
			origin.Title = "我的提问"
		}
		sources, err = noteMessageSources(ctx, tx, originID)
		if err != nil {
			return NoteExcerpt{}, err
		}
	default:
		return NoteExcerpt{}, ErrNoteSelection
	}
	if origin.NodeID != "" {
		node, err := readNoteNode(ctx, tx, userID, goalID, origin.NodeID)
		if err != nil {
			return NoteExcerpt{}, err
		}
		origin.RootID = node.RootID
	}
	citations := make([]NoteCitation, 0, len(sources))
	for index, source := range sources {
		citations = append(citations, NoteCitation{Number: index + 1, Source: source})
	}
	return appendNoteSelection(ctx, tx, nodeID, originID, origin, content, selection, citations)
}

func noteMessageSources(ctx context.Context, tx *sql.Tx, messageID string) ([]provider.Source, error) {
	rows, err := tx.QueryContext(ctx, "SELECT id,title,excerpt,url,knowledge_base FROM source_refs WHERE message_id=? ORDER BY rowid", messageID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var sources []provider.Source
	for rows.Next() {
		source := provider.Source{Provider: "zhihu"}
		if err := rows.Scan(&source.ID, &source.Title, &source.Excerpt, &source.URL, &source.KnowledgeBase); err != nil {
			return nil, err
		}
		sources = append(sources, source)
	}
	return sources, rows.Err()
}

func CarryLearningNoteExcerpt(ctx context.Context, db *sql.DB, userID, goalID, nodeID, excerptID string, selection NoteSelection) (NoteExcerpt, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return NoteExcerpt{}, err
	}
	defer tx.Rollback()
	node, err := readNoteNode(ctx, tx, userID, goalID, nodeID)
	if err != nil {
		return NoteExcerpt{}, err
	}
	if node.ID == node.RootID {
		return NoteExcerpt{}, ErrNoteSelection
	}
	var content string
	var citations []NoteCitation
	if excerptID == "" {
		edit, err := readNoteEdit(ctx, tx, node.ID)
		if err != nil {
			return NoteExcerpt{}, err
		}
		content = edit.Content
	} else {
		item, err := scanNoteExcerpt(tx.QueryRowContext(ctx,
			"SELECT id, snapshot FROM learning_note_excerpts WHERE step_id=? AND id=?", node.ID, excerptID))
		if err != nil {
			return NoteExcerpt{}, err
		}
		content, citations = item.Text, item.Citations
	}
	origin := NoteOrigin{Kind: "branch", NodeID: node.ID, RootID: node.RootID, Title: node.Title}
	return appendNoteSelection(ctx, tx, node.RootID, excerptID, origin, content, selection, citations)
}

func appendNoteSelection(ctx context.Context, tx *sql.Tx, nodeID, originID string, origin NoteOrigin, content string, selection NoteSelection, available []NoteCitation) (NoteExcerpt, error) {
	text := strings.TrimSpace(noteLineEndings.Replace(selection.Text))
	if text == "" || !strings.Contains(noteLineEndings.Replace(content), text) {
		return NoteExcerpt{}, ErrNoteSelection
	}
	item := NoteExcerpt{Text: text, Origin: origin, Citations: []NoteCitation{}}
	included := make(map[int]bool, len(selection.CitationNumbers))
	for _, number := range selection.CitationNumbers {
		included[number] = true
	}
	for _, citation := range available {
		if selection.CitationNumbers == nil || included[citation.Number] {
			item.Citations = append(item.Citations, citation)
			delete(included, citation.Number)
		}
	}
	if len(included) != 0 {
		return NoteExcerpt{}, ErrNoteSelection
	}
	saved, err := appendLearningNoteExcerpt(ctx, tx, nodeID, originID, item)
	if err != nil {
		return NoteExcerpt{}, err
	}
	return saved, tx.Commit()
}

func appendLearningNoteExcerpt(ctx context.Context, tx *sql.Tx, nodeID, originID string, item NoteExcerpt) (NoteExcerpt, error) {
	snapshot, err := json.Marshal(item)
	if err != nil {
		return NoteExcerpt{}, err
	}
	// Keep the original deduplication key so retries from older clients can
	// attach the back link to the same carried excerpt.
	digest := sha256.Sum256(append(snapshot, originID...))
	key := hex.EncodeToString(digest[:])
	existing, err := scanNoteExcerpt(tx.QueryRowContext(ctx,
		"SELECT id, snapshot FROM learning_note_excerpts WHERE step_id=? AND dedup_key=?", nodeID, key))
	if err == nil && item.Origin.Kind == "branch" && originID != "" && existing.Origin.ExcerptID == "" {
		_, err = tx.ExecContext(ctx, `UPDATE learning_note_excerpts SET snapshot=json_set(snapshot,'$.origin.excerpt_id',?) WHERE id=?`,
			originID, existing.ID)
		if err != nil {
			return NoteExcerpt{}, err
		}
		existing.Origin.ExcerptID = originID
		return existing, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return existing, err
	}
	var count int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM learning_note_excerpts WHERE step_id=?", nodeID).Scan(&count); err != nil {
		return NoteExcerpt{}, err
	}
	if count >= maxNoteExcerpts {
		return NoteExcerpt{}, ErrNoteExcerptLimit
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO learning_notes(step_id) VALUES(?) ON CONFLICT DO NOTHING", nodeID); err != nil {
		return NoteExcerpt{}, err
	}
	if item.Origin.Kind == "branch" && originID != "" {
		item.Origin.ExcerptID = originID
		snapshot, err = json.Marshal(item)
		if err != nil {
			return NoteExcerpt{}, err
		}
	}
	item.ID = rand.Text()
	if _, err := tx.ExecContext(ctx, "INSERT INTO learning_note_excerpts(id,step_id,dedup_key,snapshot) VALUES(?,?,?,?)",
		item.ID, nodeID, key, string(snapshot)); err != nil {
		return NoteExcerpt{}, err
	}
	return item, nil
}

func scanNoteExcerpt(row interface{ Scan(...any) error }) (NoteExcerpt, error) {
	var id string
	var snapshot []byte
	if err := row.Scan(&id, &snapshot); err != nil {
		return NoteExcerpt{}, err
	}
	var item NoteExcerpt
	if err := json.Unmarshal(snapshot, &item); err != nil {
		return NoteExcerpt{}, err
	}
	item.ID = id
	return item, nil
}
