package collect

import (
	"database/sql"
	"errors"
	"time"
)

func (c *Collector) writeSourceRun(jobID int64, key string, started, finished time.Time,
	status, errText string, browser bool, found, newCount, updated, unchanged, excluded, removed, refused int) {
	_, err := c.db.Exec(
		`INSERT OR REPLACE INTO source_run
		 (job_id, source, started, finished, status, found, new, updated, unchanged, excluded, removed, refused, error, browser)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		jobID, key,
		started.UTC().Format(time.RFC3339), finished.UTC().Format(time.RFC3339),
		status, found, newCount, updated, unchanged, excluded, removed, refused, errText, browser,
	)
	if err != nil {
		c.log.Warn("collect: write source_run", "key", key, "error", err)
	}
}

func (c *Collector) sourceRunTotals(jobID int64) (seen, stored int) {
	err := c.db.QueryRow(`SELECT COALESCE(SUM(found), 0), COALESCE(SUM(new), 0) FROM source_run WHERE job_id = ?`, jobID).Scan(&seen, &stored)
	if err != nil {
		c.log.Warn("collect: source_run totals", "job", jobID, "error", err)
	}
	return seen, stored
}

func (c *Collector) querySourceRuns(key string, browser bool) []sourceRunRec {
	rows, err := c.db.Query(
		`SELECT started, status, found, new, refused, error
		 FROM source_run WHERE source = ? AND browser = ? ORDER BY job_id DESC`,
		key, browser,
	)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []sourceRunRec
	for rows.Next() {
		var r sourceRunRec
		var startedStr string
		if err := rows.Scan(&startedStr, &r.status, &r.found, &r.newCnt, &r.refused, &r.errText); err != nil {
			continue
		}
		r.started, _ = time.Parse(time.RFC3339, startedStr)
		out = append(out, r)
	}
	return out
}

type readKey struct {
	source  string
	browser bool
}

func (c *Collector) attentionSources() map[readKey]bool {
	rows, err := c.db.Query(`SELECT source, browser FROM (SELECT source, browser, status, ROW_NUMBER() OVER (PARTITION BY source, browser ORDER BY started DESC) rn FROM source_run) WHERE rn<=3 GROUP BY source, browser HAVING COUNT(*)=3 AND SUM(status='ok')=0`)
	if err != nil {
		return nil
	}
	defer rows.Close()
	out := make(map[readKey]bool)
	for rows.Next() {
		var k readKey
		if rows.Scan(&k.source, &k.browser) == nil {
			out[k] = true
		}
	}
	return out
}

func (c *Collector) lastServerRead(key string) (status, errText string) {
	err := c.db.QueryRow(`SELECT status, error FROM source_run WHERE source = ? AND browser = 0 ORDER BY job_id DESC LIMIT 1`, key).Scan(&status, &errText)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		c.log.Warn("collect: last server read lookup failed", "source", key, "err", err)
	}
	return status, errText
}

func (c *Collector) lastBrowserRead(key string) (jobID int64, started time.Time, found bool) {
	var at string
	if err := c.db.QueryRow(`SELECT job_id, started FROM source_run WHERE source = ? AND browser = 1 ORDER BY job_id DESC LIMIT 1`, key).Scan(&jobID, &at); err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			c.log.Warn("collect: last browser read lookup failed", "source", key, "err", err)
		}
		return 0, time.Time{}, false
	}
	started, _ = time.Parse(time.RFC3339, at)
	return jobID, started, true
}
