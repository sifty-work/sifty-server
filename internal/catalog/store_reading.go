package catalog

const (
	FullText        = `v.text_state='full'`
	NotExpired      = `(v.expires_at='' OR v.expires_at>?)`
	CompanyKey      = `substr(v.identity, 1, instr(v.identity, '|') - 1)`
	HasCompanyKey   = `instr(v.identity, '|') > 1`
	PublishedOrSeen = `COALESCE(NULLIF(v.published_at, ''), v.first_seen)`
	OldestSeenFirst = `v.first_seen ASC, v.id ASC`
)
