-- Keep transcripts available to the learner while excluding older turns from model context.
ALTER TABLE users ADD COLUMN context_after_sequence INTEGER NOT NULL DEFAULT 0 CHECK (context_after_sequence >= 0);
