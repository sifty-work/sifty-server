DELETE FROM job
WHERE kind = 'locate'
  AND state NOT IN ('queued', 'running')
  AND subject IN (
        SELECT CAST(e.vacancy AS TEXT)
        FROM employer_page e
        WHERE e.url = '' AND e.email = '' AND e.typed = 0 AND e.manual = 0
          AND EXISTS (SELECT 1 FROM decision d WHERE d.vacancy = e.vacancy AND d.stage = 'shortlist'));

DELETE FROM employer_page
WHERE url = '' AND email = '' AND typed = 0 AND manual = 0
  AND EXISTS (SELECT 1 FROM decision d WHERE d.vacancy = employer_page.vacancy AND d.stage = 'shortlist');
