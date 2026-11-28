ALTER TABLE application_field ADD COLUMN asks    TEXT    NOT NULL DEFAULT '[]';
ALTER TABLE application_field ADD COLUMN sources TEXT    NOT NULL DEFAULT '[]';
ALTER TABLE application_field ADD COLUMN ready   INTEGER NOT NULL DEFAULT 0;
ALTER TABLE application_field DROP COLUMN evidence;
ALTER TABLE answer_version ADD COLUMN asks    TEXT NOT NULL DEFAULT '[]';
ALTER TABLE answer_version ADD COLUMN sources TEXT NOT NULL DEFAULT '[]';
