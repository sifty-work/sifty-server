CREATE TABLE account_identity (
    account INTEGER NOT NULL REFERENCES account(id) ON DELETE CASCADE,
    provider TEXT NOT NULL CHECK (provider IN ('google', 'github')),
    subject TEXT NOT NULL,
    email TEXT NOT NULL,
    linked_at TEXT NOT NULL,
    PRIMARY KEY (provider, subject)
);

CREATE INDEX account_identity_account ON account_identity(account);
