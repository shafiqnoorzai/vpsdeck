package store

// SetUserTOTPSecret stores a pending TOTP secret (not yet enabled).
func (s *Store) SetUserTOTPSecret(id int64, secret string) error {
	_, err := s.db.Exec(`UPDATE users SET totp_secret = ?, totp_enabled = 0, recovery_codes = '' WHERE id = ?`, secret, id)
	return err
}

// EnableUserTOTP activates TOTP with its recovery-code hashes.
func (s *Store) EnableUserTOTP(id int64, secret, recoveryCodes string) error {
	_, err := s.db.Exec(`UPDATE users SET totp_secret = ?, totp_enabled = 1, recovery_codes = ? WHERE id = ?`, secret, recoveryCodes, id)
	return err
}

// DisableUserTOTP clears the secret, enabled flag and recovery codes.
func (s *Store) DisableUserTOTP(id int64) error {
	_, err := s.db.Exec(`UPDATE users SET totp_secret = '', totp_enabled = 0, recovery_codes = '' WHERE id = ?`, id)
	return err
}

// UpdateUserRecoveryCodes replaces the remaining recovery-code hashes.
func (s *Store) UpdateUserRecoveryCodes(id int64, codes string) error {
	_, err := s.db.Exec(`UPDATE users SET recovery_codes = ? WHERE id = ?`, codes, id)
	return err
}
