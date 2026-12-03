package migrations

import (
	"context"
	"database/sql"
	_ "embed"
	"fmt"
)

//go:embed 001_initial.sql
var initialSchema string

//go:embed 002_memory_context.sql
var memoryContextSchema string

//go:embed 003_message_step.sql
var messageStepSchema string

//go:embed 004_knowledge_cards.sql
var knowledgeCardsSchema string

//go:embed 005_review_tasks.sql
var reviewTasksSchema string

//go:embed 006_companion_settings.sql
var companionSettingsSchema string

// Apply installs the schema and its version together in one transaction.
func Apply(ctx context.Context, db *sql.DB) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var version int
	if err := tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	steps := []string{initialSchema, memoryContextSchema, messageStepSchema, knowledgeCardsSchema, reviewTasksSchema, companionSettingsSchema}
	if version < 0 || version > len(steps) {
		return fmt.Errorf("unsupported database schema version %d", version)
	}
	for i := version; i < len(steps); i++ {
		if _, err := tx.ExecContext(ctx, steps[i]); err != nil {
			return fmt.Errorf("apply migration %d: %w", i+1, err)
		}
		if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", i+1)); err != nil {
			return err
		}
	}
	return tx.Commit()
}
