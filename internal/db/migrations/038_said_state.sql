ALTER TABLE said ADD COLUMN state    TEXT NOT NULL DEFAULT 'kept';
ALTER TABLE said ADD COLUMN original TEXT NOT NULL DEFAULT '';
UPDATE said SET original = text;
CREATE TRIGGER said_drop_proposed BEFORE DELETE ON vacancy
BEGIN
    DELETE FROM said WHERE vacancy = OLD.id AND state = 'proposed';
END;
