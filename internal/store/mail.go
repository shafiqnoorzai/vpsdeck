package store

import "database/sql"

// ---------- Mail ----------

func (s *Store) ListMailDomains() ([]MailDomain, error) {
	rows, err := s.db.Query(`SELECT m.domain,m.dkim_selector,m.dkim_public_key,m.dkim_created_at,m.created_at,
		(SELECT COUNT(*) FROM mailboxes b WHERE b.domain = m.domain),
		(SELECT COUNT(*) FROM aliases a WHERE a.domain = m.domain)
		FROM mail_domains m ORDER BY m.domain`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []MailDomain{}
	for rows.Next() {
		var d MailDomain
		if err := rows.Scan(&d.Domain, &d.DKIMSelector, &d.DKIMPublicKey, &d.DKIMCreatedAt, &d.CreatedAt, &d.MailboxCount, &d.AliasCount); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (s *Store) MailDomainByName(domain string) (MailDomain, error) {
	var d MailDomain
	err := s.db.QueryRow(`SELECT m.domain,m.dkim_selector,m.dkim_public_key,m.dkim_created_at,m.created_at,
		(SELECT COUNT(*) FROM mailboxes b WHERE b.domain = m.domain),
		(SELECT COUNT(*) FROM aliases a WHERE a.domain = m.domain)
		FROM mail_domains m WHERE m.domain = ? COLLATE NOCASE`, domain).
		Scan(&d.Domain, &d.DKIMSelector, &d.DKIMPublicKey, &d.DKIMCreatedAt, &d.CreatedAt, &d.MailboxCount, &d.AliasCount)
	return d, err
}

func (s *Store) CreateMailDomain(domain string) error {
	_, err := s.db.Exec(`INSERT INTO mail_domains(domain,created_at) VALUES(?,?)`, domain, now())
	return err
}

func (s *Store) DeleteMailDomain(domain string) error {
	res, err := s.db.Exec(`DELETE FROM mail_domains WHERE domain = ? COLLATE NOCASE`, domain)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

func (s *Store) SetMailDKIM(domain, selector, publicKey string) error {
	res, err := s.db.Exec(`UPDATE mail_domains SET dkim_selector=?, dkim_public_key=?, dkim_created_at=? WHERE domain = ? COLLATE NOCASE`,
		selector, publicKey, now(), domain)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

func (s *Store) ListMailboxes() ([]Mailbox, error) {
	rows, err := s.db.Query(`SELECT id,email,domain,local_part,display_name,quota_mb,created_at FROM mailboxes ORDER BY email`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Mailbox{}
	for rows.Next() {
		var m Mailbox
		if err := rows.Scan(&m.ID, &m.Email, &m.Domain, &m.LocalPart, &m.DisplayName, &m.QuotaMB, &m.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *Store) MailboxByID(id int64) (Mailbox, error) {
	var m Mailbox
	err := s.db.QueryRow(`SELECT id,email,domain,local_part,display_name,quota_mb,created_at FROM mailboxes WHERE id = ?`, id).
		Scan(&m.ID, &m.Email, &m.Domain, &m.LocalPart, &m.DisplayName, &m.QuotaMB, &m.CreatedAt)
	return m, err
}

func (s *Store) CreateMailbox(m Mailbox) (Mailbox, error) {
	ts := now()
	res, err := s.db.Exec(`INSERT INTO mailboxes(email,domain,local_part,display_name,quota_mb,created_at) VALUES(?,?,?,?,?,?)`,
		m.Email, m.Domain, m.LocalPart, m.DisplayName, m.QuotaMB, ts)
	if err != nil {
		return Mailbox{}, err
	}
	m.ID, _ = res.LastInsertId()
	m.CreatedAt = ts
	return m, nil
}

func (s *Store) DeleteMailbox(id int64) error {
	res, err := s.db.Exec(`DELETE FROM mailboxes WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

func (s *Store) ListMailAliases() ([]MailAlias, error) {
	rows, err := s.db.Query(`SELECT id,source,destination,domain,created_at FROM aliases ORDER BY source`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []MailAlias{}
	for rows.Next() {
		var a MailAlias
		if err := rows.Scan(&a.ID, &a.Source, &a.Destination, &a.Domain, &a.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (s *Store) MailAliasByID(id int64) (MailAlias, error) {
	var a MailAlias
	err := s.db.QueryRow(`SELECT id,source,destination,domain,created_at FROM aliases WHERE id = ?`, id).
		Scan(&a.ID, &a.Source, &a.Destination, &a.Domain, &a.CreatedAt)
	return a, err
}

func (s *Store) CreateMailAlias(a MailAlias) (MailAlias, error) {
	ts := now()
	res, err := s.db.Exec(`INSERT INTO aliases(source,destination,domain,created_at) VALUES(?,?,?,?)`,
		a.Source, a.Destination, a.Domain, ts)
	if err != nil {
		return MailAlias{}, err
	}
	a.ID, _ = res.LastInsertId()
	a.CreatedAt = ts
	return a, nil
}

func (s *Store) DeleteMailAlias(id int64) error {
	res, err := s.db.Exec(`DELETE FROM aliases WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// ---------- Backups ----------

func (s *Store) ListBackups() ([]Backup, error) {
	rows, err := s.db.Query(`SELECT id,kind,target,filename,size,status,auto,offsite_at,offsite_error,created_at FROM backups ORDER BY id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Backup{}
	for rows.Next() {
		var b Backup
		var auto int
		if err := rows.Scan(&b.ID, &b.Kind, &b.Target, &b.Filename, &b.Size, &b.Status, &auto, &b.OffsiteAt, &b.OffsiteError, &b.CreatedAt); err != nil {
			return nil, err
		}
		b.Auto = auto != 0
		out = append(out, b)
	}
	return out, rows.Err()
}

func (s *Store) BackupByID(id int64) (Backup, error) {
	var b Backup
	var auto int
	err := s.db.QueryRow(`SELECT id,kind,target,filename,size,status,auto,offsite_at,offsite_error,created_at FROM backups WHERE id = ?`, id).
		Scan(&b.ID, &b.Kind, &b.Target, &b.Filename, &b.Size, &b.Status, &auto, &b.OffsiteAt, &b.OffsiteError, &b.CreatedAt)
	b.Auto = auto != 0
	return b, err
}

// MarkBackupOffsite records the result of an off-site upload for a backup.
func (s *Store) MarkBackupOffsite(id int64, at int64, errText string) error {
	_, err := s.db.Exec(`UPDATE backups SET offsite_at = ?, offsite_error = ? WHERE id = ?`, at, errText, id)
	return err
}

func (s *Store) CreateBackup(b Backup) (Backup, error) {
	if b.CreatedAt == 0 {
		b.CreatedAt = now()
	}
	auto := 0
	if b.Auto {
		auto = 1
	}
	res, err := s.db.Exec(`INSERT INTO backups(kind,target,filename,size,status,auto,created_at) VALUES(?,?,?,?,?,?,?)`,
		b.Kind, b.Target, b.Filename, b.Size, b.Status, auto, b.CreatedAt)
	if err != nil {
		return Backup{}, err
	}
	b.ID, _ = res.LastInsertId()
	return b, nil
}

func (s *Store) UpdateBackup(b Backup) error {
	_, err := s.db.Exec(`UPDATE backups SET size=?, status=? WHERE id=?`, b.Size, b.Status, b.ID)
	return err
}

func (s *Store) DeleteBackup(id int64) error {
	res, err := s.db.Exec(`DELETE FROM backups WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return sql.ErrNoRows
	}
	return nil
}
