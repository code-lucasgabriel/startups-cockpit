package store

import (
	"database/sql"
	"fmt"
	"time"

	"github.com/code-lucasgabriel/startups-cockpit/model"
)

// ListPracticeAccounts returns the connected practice accounts by platform.
func (s *Store) ListPracticeAccounts() ([]model.PracticeAccount, error) {
	rows, err := s.DB.Query(`
SELECT platform, handle, secret, synced_at, sync_error, solved, points, rating
FROM practice_accounts ORDER BY platform`)
	if err != nil {
		return nil, fmt.Errorf("store: list practice accounts: %w", err)
	}
	defer rows.Close()
	var out []model.PracticeAccount
	for rows.Next() {
		var a model.PracticeAccount
		var synced sql.NullString
		if err := rows.Scan(&a.Platform, &a.Handle, &a.Secret, &synced, &a.SyncError, &a.Solved, &a.Points, &a.Rating); err != nil {
			return nil, fmt.Errorf("store: list practice accounts: %w", err)
		}
		if a.SyncedAt, err = parseNullTime(synced); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// SavePracticeAccount sets an account's handle and secret. An empty secret
// keeps the stored one unless clearSecret is set, so a form can show the
// handle without ever sending the cookie back to the page. Changing either
// clears the last sync's error.
func (s *Store) SavePracticeAccount(platform, handle, secret string, clearSecret bool) error {
	_, err := s.DB.Exec(`
INSERT INTO practice_accounts (platform, handle, secret) VALUES (?, ?, ?)
ON CONFLICT(platform) DO UPDATE SET
	handle = excluded.handle,
	secret = CASE WHEN ? THEN '' WHEN excluded.secret <> '' THEN excluded.secret ELSE secret END,
	sync_error = ''`, platform, handle, secret, clearSecret)
	if err != nil {
		return fmt.Errorf("store: save practice account %s: %w", platform, err)
	}
	return nil
}

// DeletePracticeAccount disconnects a platform. Evidence already imported
// from it stays: it records practice that happened.
func (s *Store) DeletePracticeAccount(platform string) error {
	if _, err := s.DB.Exec(`DELETE FROM practice_accounts WHERE platform = ?`, platform); err != nil {
		return fmt.Errorf("store: delete practice account %s: %w", platform, err)
	}
	return nil
}

// RecordPracticeSync stores a sync's outcome. A failed sync keeps the
// totals of the last good one and only records the error. A non-empty
// handle, the user name the site reported, replaces the one typed.
func (s *Store) RecordPracticeSync(platform string, at time.Time, solved int, points float64, rating int, handle string, syncErr error) error {
	var r sql.Result
	var err error
	if syncErr != nil {
		r, err = s.DB.Exec(`UPDATE practice_accounts SET sync_error = ? WHERE platform = ?`, syncErr.Error(), platform)
	} else {
		r, err = s.DB.Exec(`
UPDATE practice_accounts SET synced_at = ?, sync_error = '', solved = ?, points = ?, rating = ?,
  handle = CASE WHEN ? <> '' THEN ? ELSE handle END
WHERE platform = ?`, fmtTime(at), solved, points, rating, handle, handle, platform)
	}
	if err != nil {
		return fmt.Errorf("store: record practice sync %s: %w", platform, err)
	}
	if n, _ := r.RowsAffected(); n == 0 {
		return fmt.Errorf("store: record practice sync %s: %w", platform, ErrNotFound)
	}
	return nil
}
