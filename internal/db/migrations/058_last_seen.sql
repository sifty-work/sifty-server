ALTER TABLE account ADD COLUMN last_seen TEXT NOT NULL DEFAULT '';

UPDATE account SET last_seen = max(
    created_at,
    CASE WHEN last_sign_in > '' THEN last_sign_in ELSE created_at END,
    COALESCE((SELECT MAX(s.last_used_at) FROM session s WHERE s.account_id = account.id AND s.last_used_at > ''), created_at)
);

CREATE TRIGGER session_last_seen_on_renewal
AFTER UPDATE OF last_used_at ON session
BEGIN
    UPDATE account SET last_seen = NEW.last_used_at WHERE id = NEW.account_id AND NEW.last_used_at > last_seen;
END;
