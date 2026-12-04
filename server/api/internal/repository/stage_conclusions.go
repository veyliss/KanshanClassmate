package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"

	"kanshan.local/api/internal/provider"
)

var ErrConclusionMaterial = errors.New("branch has no material for a conclusion")

func ConclusionMaterial(ctx context.Context, db *sql.DB, userID, goalID, nodeID string) (provider.ConclusionContext, []provider.Source, error) {
	var material provider.ConclusionContext
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return material, nil, err
	}
	defer tx.Rollback()
	node, err := readConclusionBranch(ctx, tx, userID, goalID, nodeID)
	if err != nil {
		return material, nil, err
	}
	material.Branch = trimRunes(node.Title, 800)
	if err := tx.QueryRowContext(ctx, "SELECT substr(title,1,400) FROM learning_steps WHERE id=?", node.RootID).Scan(&material.Stage); err != nil {
		return material, nil, err
	}
	edit, err := readNoteEdit(ctx, tx, node.ID)
	if err != nil {
		return material, nil, err
	}
	material.Note = trimRunes(edit.Content, 2400)
	history, err := conclusionTurns(ctx, tx, userID, node.ID)
	if err != nil {
		return material, nil, err
	}
	sources, err := conclusionExcerpts(ctx, tx, node.ID, &material)
	if err != nil {
		return material, nil, err
	}
	for _, turn := range history {
		if turn.Role == "assistant" {
			messageSources, err := noteMessageSources(ctx, tx, turn.id)
			if err != nil {
				return material, nil, err
			}
			for i, source := range messageSources {
				addConclusionCitation(&turn.ConclusionPassage, &sources, i+1, source)
			}
		}
		material.Turns = append(material.Turns, turn.ConclusionPassage)
	}
	slices.Reverse(material.Turns)
	if len(history) == 0 && material.Note == "" && len(material.Excerpts) == 0 {
		return material, nil, ErrConclusionMaterial
	}
	for i, source := range sources {
		material.Sources = append(material.Sources, provider.ConclusionSource{
			Number: i + 1, Title: trimRunes(source.Title, 240), Excerpt: trimRunes(source.Excerpt, 500),
		})
	}
	return material, sources, nil
}

func trimRunes(value string, limit int) string {
	runes := []rune(value)
	if len(runes) > limit {
		return string(runes[:limit])
	}
	return value
}

type conclusionTurn struct {
	id string
	provider.ConclusionPassage
}

func conclusionTurns(ctx context.Context, tx *sql.Tx, userID, nodeID string) ([]conclusionTurn, error) {
	rows, err := tx.QueryContext(ctx, `SELECT m.id,m.role,substr(m.content,1,1600) FROM messages m
		WHERE m.step_id=? AND m.status='completed'
		AND m.sequence>(SELECT context_after_sequence FROM users WHERE id=?)
		ORDER BY m.sequence DESC LIMIT 10`, nodeID, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var turns []conclusionTurn
	for rows.Next() {
		var turn conclusionTurn
		if err := rows.Scan(&turn.id, &turn.Role, &turn.Content); err != nil {
			return nil, err
		}
		turns = append(turns, turn)
	}
	return turns, rows.Err()
}

func conclusionExcerpts(ctx context.Context, tx *sql.Tx, nodeID string, material *provider.ConclusionContext) ([]provider.Source, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id, snapshot FROM learning_note_excerpts WHERE step_id=? ORDER BY rowid DESC LIMIT 8`, nodeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var sources []provider.Source
	for rows.Next() {
		item, err := scanNoteExcerpt(rows)
		if err != nil {
			return nil, err
		}
		excerpt := provider.ConclusionPassage{Content: trimRunes(item.Text, 500)}
		for _, citation := range item.Citations {
			addConclusionCitation(&excerpt, &sources, citation.Number, citation.Source)
		}
		material.Excerpts = append(material.Excerpts, excerpt)
	}
	return sources, rows.Err()
}

func addConclusionCitation(passage *provider.ConclusionPassage, sources *[]provider.Source, number int, source provider.Source) {
	if source.ID == "" {
		return
	}
	index := slices.IndexFunc(*sources, func(item provider.Source) bool { return item.ID == source.ID })
	if index == -1 {
		if len(*sources) >= provider.ConclusionSourceLimit {
			return
		}
		index = len(*sources)
		*sources = append(*sources, source)
	}
	if passage.CitationMap == nil {
		passage.CitationMap = make(map[int]int)
	}
	passage.CitationMap[number] = index + 1
}

func readConclusionBranch(ctx context.Context, tx *sql.Tx, userID, goalID, nodeID string) (noteNode, error) {
	node, err := readNoteNode(ctx, tx, userID, goalID, nodeID)
	if err == nil && node.ID == node.RootID {
		return node, ErrNoteSelection
	}
	return node, err
}

func SaveStageConclusion(ctx context.Context, db *sql.DB, userID, goalID, nodeID, text string, details provider.ConclusionDetails, sourceIDs []string) (NoteExcerpt, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return NoteExcerpt{}, err
	}
	defer tx.Rollback()
	node, err := readConclusionBranch(ctx, tx, userID, goalID, nodeID)
	if err != nil {
		return NoteExcerpt{}, err
	}
	item := NoteExcerpt{
		Text: text, Conclusion: &details, Citations: []NoteCitation{},
		Origin: NoteOrigin{Kind: "branch", NodeID: node.ID, RootID: node.RootID, Title: node.Title},
	}
	err = tx.QueryRowContext(ctx, `SELECT COALESCE((SELECT m.id FROM messages m WHERE m.step_id=? AND m.role='user'
		AND m.sequence>(SELECT context_after_sequence FROM users WHERE id=?) ORDER BY m.sequence LIMIT 1),'')`,
		node.ID, userID).Scan(&item.Origin.MessageID)
	if err != nil {
		return NoteExcerpt{}, err
	}
	used := make(map[string]bool, len(sourceIDs))
	for _, id := range sourceIDs {
		if id == "" || used[id] {
			return NoteExcerpt{}, ErrNoteSelection
		}
		used[id] = true
		source, err := conclusionSourceByID(ctx, tx, userID, node.ID, id)
		if errors.Is(err, sql.ErrNoRows) {
			return NoteExcerpt{}, ErrNoteSelection
		}
		if err != nil {
			return NoteExcerpt{}, err
		}
		item.Citations = append(item.Citations, NoteCitation{Number: len(item.Citations) + 1, Source: source})
	}
	saved, err := appendLearningNoteExcerpt(ctx, tx, node.RootID, "", item)
	if err != nil {
		return NoteExcerpt{}, err
	}
	saved, err = scanNoteExcerpt(tx.QueryRowContext(ctx, noteExcerptWithOrigin+" WHERE e.step_id=? AND e.id=?", goalID, node.RootID, saved.ID))
	if err != nil {
		return NoteExcerpt{}, err
	}
	return saved, tx.Commit()
}

func conclusionSourceByID(ctx context.Context, tx *sql.Tx, userID, nodeID, id string) (provider.Source, error) {
	source := provider.Source{Provider: "zhihu"}
	err := tx.QueryRowContext(ctx, `SELECT r.id,r.title,r.excerpt,r.url,r.knowledge_base FROM source_refs r
		JOIN messages m ON m.id=r.message_id
		WHERE m.step_id=? AND m.role='assistant' AND m.status='completed' AND r.id=?
		AND m.sequence>(SELECT context_after_sequence FROM users WHERE id=?)`, nodeID, id, userID).
		Scan(&source.ID, &source.Title, &source.Excerpt, &source.URL, &source.KnowledgeBase)
	if !errors.Is(err, sql.ErrNoRows) {
		return source, err
	}
	// Note excerpts are server-authored snapshots, scoped to this owned branch.
	var data string
	err = tx.QueryRowContext(ctx, `SELECT json_extract(c.value,'$.source') FROM learning_note_excerpts e
		JOIN json_each(e.snapshot,'$.citations') c
		WHERE e.step_id=? AND json_extract(c.value,'$.source.id')=? ORDER BY e.rowid DESC LIMIT 1`, nodeID, id).Scan(&data)
	if err != nil {
		return source, err
	}
	return source, json.Unmarshal([]byte(data), &source)
}

func LatestStageConclusion(ctx context.Context, db *sql.DB, userID, goalID, nodeID string) (*NoteExcerpt, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	node, err := readNoteNode(ctx, tx, userID, goalID, nodeID)
	if err != nil {
		return nil, err
	}
	if node.ID != node.RootID {
		return nil, ErrNoteSelection
	}
	item, err := scanNoteExcerpt(tx.QueryRowContext(ctx, noteExcerptWithOrigin+
		" WHERE e.step_id=? AND json_type(e.snapshot,'$.conclusion')='object' ORDER BY e.rowid DESC LIMIT 1", goalID, node.ID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &item, nil
}
