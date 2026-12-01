ALTER TABLE account ADD COLUMN models INTEGER NOT NULL DEFAULT 1;
ALTER TABLE account ADD COLUMN temporary INTEGER NOT NULL DEFAULT 0;
ALTER TABLE account ADD COLUMN last_sign_in TEXT NOT NULL DEFAULT '';

CREATE TRIGGER session_sets_last_sign_in AFTER INSERT ON session
BEGIN
    UPDATE account SET last_sign_in = NEW.created_at WHERE id = NEW.account_id;
END;
