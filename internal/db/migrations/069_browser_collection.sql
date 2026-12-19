ALTER TABLE source_run ADD COLUMN browser INTEGER NOT NULL DEFAULT 0;

CREATE TABLE vacancy_source_by_source (
    vacancy_id INTEGER NOT NULL REFERENCES vacancy(id) ON DELETE CASCADE,
    source     TEXT    NOT NULL,
    url        TEXT    NOT NULL,
    seen_at    TEXT    NOT NULL,
    missed     INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (vacancy_id, source, url),
    UNIQUE (source, url)
);

INSERT INTO vacancy_source_by_source (vacancy_id, source, url, seen_at, missed)
SELECT vacancy_id, source, url, seen_at, missed FROM vacancy_source ORDER BY rowid;

DROP TABLE vacancy_source;
ALTER TABLE vacancy_source_by_source RENAME TO vacancy_source;

CREATE INDEX vacancy_source_url ON vacancy_source (url);
