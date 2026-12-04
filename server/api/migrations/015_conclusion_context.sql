ALTER TABLE messages ADD COLUMN conclusion_context TEXT CHECK (conclusion_context IS NULL OR json_type(conclusion_context) = 'object');
