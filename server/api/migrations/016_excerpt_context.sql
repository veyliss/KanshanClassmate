ALTER TABLE messages ADD COLUMN excerpt_context TEXT CHECK (excerpt_context IS NULL OR json_type(excerpt_context) = 'object');
