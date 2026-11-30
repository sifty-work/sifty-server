ALTER TABLE me ADD COLUMN account INTEGER REFERENCES account(id) ON DELETE CASCADE;
ALTER TABLE profile ADD COLUMN account INTEGER REFERENCES account(id) ON DELETE CASCADE;
ALTER TABLE document ADD COLUMN account INTEGER REFERENCES account(id) ON DELETE CASCADE;
ALTER TABLE qa ADD COLUMN account INTEGER REFERENCES account(id) ON DELETE CASCADE;
ALTER TABLE said ADD COLUMN account INTEGER REFERENCES account(id) ON DELETE CASCADE;

DELETE FROM me WHERE data = '{}';
DELETE FROM profile
WHERE id = 1
  AND data = '{"name":"Profile 1"}'
  AND NOT EXISTS (SELECT 1 FROM decision WHERE profile = 1)
  AND NOT EXISTS (SELECT 1 FROM exclusion WHERE profile_id = 1)
  AND NOT EXISTS (SELECT 1 FROM shortlist_check WHERE profile = 1)
  AND NOT EXISTS (SELECT 1 FROM application WHERE profile = 1);
DELETE FROM sqlite_sequence WHERE name = 'profile' AND NOT EXISTS (SELECT 1 FROM profile);

CREATE UNIQUE INDEX me_account ON me(account);
CREATE INDEX profile_account ON profile(account);
CREATE INDEX document_account ON document(account);
CREATE INDEX qa_account ON qa(account);
CREATE INDEX said_account ON said(account);

DROP INDEX document_one_cv;
CREATE UNIQUE INDEX document_one_cv ON document(account, cv) WHERE cv = 1;
DROP INDEX document_address_key;
CREATE UNIQUE INDEX document_address_key ON document(account, address_key) WHERE address_key != '';

CREATE TABLE exclusion_account (
    id         INTEGER PRIMARY KEY,
    account    INTEGER REFERENCES account(id) ON DELETE CASCADE,
    kind       TEXT    NOT NULL CHECK(kind IN ('word', 'company')),
    value      TEXT    NOT NULL,
    norm       TEXT    NOT NULL,
    profile_id INTEGER NOT NULL DEFAULT 0,
    created    TEXT    NOT NULL,
    UNIQUE(account, kind, norm, profile_id)
);
INSERT INTO exclusion_account (id, kind, value, norm, profile_id, created)
SELECT id, kind, value, norm, profile_id, created FROM exclusion;
DROP TABLE exclusion;
ALTER TABLE exclusion_account RENAME TO exclusion;

CREATE TABLE account_setting (
    account INTEGER NOT NULL REFERENCES account(id) ON DELETE CASCADE,
    key     TEXT    NOT NULL,
    value   TEXT    NOT NULL DEFAULT '',
    PRIMARY KEY (account, key)
);
