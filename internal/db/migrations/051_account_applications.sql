CREATE TABLE vacancy_seen (
    account INTEGER REFERENCES account(id) ON DELETE CASCADE,
    vacancy INTEGER NOT NULL REFERENCES vacancy(id) ON DELETE CASCADE,
    seen_at TEXT    NOT NULL,
    PRIMARY KEY (account, vacancy)
);
INSERT INTO vacancy_seen (account, vacancy, seen_at) SELECT NULL, id, seen_at FROM vacancy WHERE seen_at <> '';
ALTER TABLE vacancy DROP COLUMN seen_at;

CREATE TABLE application_form_account (
    id            INTEGER PRIMARY KEY,
    account       INTEGER REFERENCES account(id) ON DELETE CASCADE,
    vacancy       INTEGER NOT NULL REFERENCES vacancy(id) ON DELETE CASCADE,
    url           TEXT    NOT NULL,
    system        TEXT    NOT NULL DEFAULT '',
    state         TEXT    NOT NULL,
    reason        TEXT    NOT NULL DEFAULT '',
    read_at       TEXT    NOT NULL,
    employer_text TEXT    NOT NULL DEFAULT '',
    UNIQUE (account, vacancy)
);
CREATE TABLE application_field_account (
    form      INTEGER NOT NULL REFERENCES application_form_account(id) ON DELETE CASCADE,
    key       TEXT    NOT NULL,
    position  INTEGER NOT NULL,
    label     TEXT    NOT NULL,
    kind      TEXT    NOT NULL,
    required  INTEGER NOT NULL,
    options   TEXT    NOT NULL DEFAULT '[]',
    answer    TEXT    NOT NULL DEFAULT '[]',
    source    TEXT    NOT NULL DEFAULT '',
    note      TEXT    NOT NULL DEFAULT '',
    revision  INTEGER NOT NULL DEFAULT 0,
    asks      TEXT    NOT NULL DEFAULT '[]',
    sources   TEXT    NOT NULL DEFAULT '[]',
    ready     INTEGER NOT NULL DEFAULT 0,
    removed   INTEGER NOT NULL DEFAULT 0,
    changed   INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (form, key)
) WITHOUT ROWID;
CREATE TABLE answer_version_account (
    form       INTEGER NOT NULL REFERENCES application_form_account(id) ON DELETE CASCADE,
    key        TEXT    NOT NULL,
    position   INTEGER NOT NULL,
    answer     TEXT    NOT NULL,
    source     TEXT    NOT NULL,
    created_at TEXT    NOT NULL,
    asks       TEXT    NOT NULL DEFAULT '[]',
    sources    TEXT    NOT NULL DEFAULT '[]',
    PRIMARY KEY (form, key, position)
) WITHOUT ROWID;

INSERT INTO application_form_account (id, account, vacancy, url, system, state, reason, read_at, employer_text)
SELECT vacancy, NULL, vacancy, url, system, state, reason, read_at, employer_text FROM application_form;
INSERT INTO application_field_account (form, key, position, label, kind, required, options, answer, source, note, revision, asks, sources, ready, removed, changed)
SELECT form, key, position, label, kind, required, options, answer, source, note, revision, asks, sources, ready, removed, changed FROM application_field;
INSERT INTO answer_version_account (form, key, position, answer, source, created_at, asks, sources)
SELECT form, key, position, answer, source, created_at, asks, sources FROM answer_version;

DROP TABLE answer_version;
DROP TABLE application_field;
DROP TABLE application_form;
ALTER TABLE application_form_account RENAME TO application_form;
ALTER TABLE application_field_account RENAME TO application_field;
ALTER TABLE answer_version_account RENAME TO answer_version;

DELETE FROM job WHERE kind IN ('prepare', 'answer_stored') AND state IN ('queued', 'running', 'interrupted');
