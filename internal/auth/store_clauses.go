package auth

const ActiveAccountIDs = `SELECT id FROM account WHERE state='active'`

const ActiveAccountCount = `SELECT count(*) FROM account WHERE state='active'`
