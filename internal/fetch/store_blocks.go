package fetch

func (s *DomainBlocks) blockedUntil(domain string) (string, error) {
	var until string
	err := s.db.QueryRow(
		`SELECT until FROM domain_block WHERE domain = ?`, domain,
	).Scan(&until)
	return until, err
}

func (s *DomainBlocks) setBlock(domain, until string) {
	s.db.Exec(
		`INSERT INTO domain_block (domain, until) VALUES (?, ?)
         ON CONFLICT(domain) DO UPDATE SET until = excluded.until`,
		domain, until,
	)
}
