ALTER TABLE account ADD COLUMN role TEXT NOT NULL DEFAULT 'member' CHECK (role IN ('administrator', 'member'));
ALTER TABLE account ADD COLUMN state TEXT NOT NULL DEFAULT 'pending' CHECK (state IN ('pending', 'active', 'disabled'));
ALTER TABLE account ADD COLUMN email TEXT NOT NULL DEFAULT '';
ALTER TABLE account ADD COLUMN requested_at TEXT NOT NULL DEFAULT '';
ALTER TABLE account ADD COLUMN address TEXT NOT NULL DEFAULT '';
ALTER TABLE account ADD COLUMN network TEXT NOT NULL DEFAULT '';

UPDATE account SET role = 'administrator', state = 'active';

CREATE INDEX account_request_address ON account(address, requested_at) WHERE requested_at != '';
CREATE INDEX account_request_network ON account(network, requested_at) WHERE requested_at != '';
