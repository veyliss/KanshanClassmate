package migrations

import (
	"context"
	"database/sql"
	"database/sql/driver"
	_ "embed"
	"errors"
	"fmt"
	"time"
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

//go:embed 007_learning_path_versions.sql
var learningPathVersionsSchema string

//go:embed 008_message_reply_reference.sql
var messageReplyReferenceSchema string

//go:embed 009_source_knowledge_base.sql
var sourceKnowledgeBaseSchema string

//go:embed 010_dynamic_path_positions.sql
var dynamicPathPositionsSchema string

//go:embed 011_learning_branches.sql
var learningBranchesSchema string

//go:embed 012_path_milestones.sql
var pathMilestonesSchema string

//go:embed 013_learning_notes.sql
var learningNotesSchema string

//go:embed 014_teaching_source_status.sql
var teachingSourceStatusSchema string

//go:embed 015_conclusion_context.sql
var conclusionContextSchema string

//go:embed 016_excerpt_context.sql
var excerptContextSchema string

//go:embed 017_learning_results.sql
var learningResultsSchema string

// Apply installs the schema and its version together in one transaction.
func Apply(ctx context.Context, db *sql.DB) (err error) {
	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	steps := []string{
		initialSchema, memoryContextSchema, messageStepSchema, knowledgeCardsSchema, reviewTasksSchema,
		companionSettingsSchema, learningPathVersionsSchema, messageReplyReferenceSchema, sourceKnowledgeBaseSchema,
		dynamicPathPositionsSchema, learningBranchesSchema, pathMilestonesSchema, learningNotesSchema,
		teachingSourceStatusSchema, conclusionContextSchema, excerptContextSchema, learningResultsSchema,
	}
	var version int
	if err := conn.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	if version < 0 || version > len(steps) {
		return fmt.Errorf("unsupported database schema version %d", version)
	}
	if version == len(steps) {
		return nil
	}
	var foreignKeys int
	if err := conn.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&foreignKeys); err != nil {
		return err
	}
	if foreignKeys != 0 {
		if _, err := conn.ExecContext(ctx, "PRAGMA foreign_keys=OFF"); err != nil {
			return err
		}
		defer func() {
			restoreCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 4*time.Second)
			defer cancel()
			if _, restoreErr := conn.ExecContext(restoreCtx, "PRAGMA foreign_keys=ON"); restoreErr != nil {
				// An unsafe connection must never return to the pool.
				_ = conn.Raw(func(any) error { return driver.ErrBadConn })
				err = errors.Join(err, fmt.Errorf("restore SQLite foreign keys: %w", restoreErr))
			}
		}()
	}
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Another connection may have finished the upgrade while this one waited.
	if err := tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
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
	rows, err := tx.QueryContext(ctx, "PRAGMA foreign_key_check")
	if err != nil {
		return err
	}
	if rows.Next() {
		var table, parent string
		var rowID sql.NullInt64
		var constraint int
		scanErr := rows.Scan(&table, &rowID, &parent, &constraint)
		rows.Close()
		if scanErr != nil {
			return scanErr
		}
		return fmt.Errorf("migration foreign key violation in %s referencing %s", table, parent)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	return tx.Commit()
}
