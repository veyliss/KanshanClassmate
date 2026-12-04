ALTER TABLE messages ADD COLUMN source_status TEXT CHECK (source_status IS NULL OR source_status = 'unavailable');
