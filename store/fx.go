package store

import (
	"fmt"
	"strings"
	"time"
)

// SaveFX stores exchange rates for a calendar date (the date part of date,
// in UTC), as units of each currency per 1 USD. Existing rates for that date
// and currency are replaced.
func (s *Store) SaveFX(date time.Time, perUSD map[string]float64) error {
	d := date.UTC().Format(dateLayout)
	tx, err := s.DB.Begin()
	if err != nil {
		return fmt.Errorf("store: save fx %s: %w", d, err)
	}
	defer rollback(tx)
	for cur, rate := range perUSD {
		if _, err := tx.Exec(`INSERT INTO fx_rates (date, currency, per_usd) VALUES (?, ?, ?)
ON CONFLICT(date, currency) DO UPDATE SET per_usd = excluded.per_usd`,
			d, strings.ToUpper(cur), rate); err != nil {
			return fmt.Errorf("store: save fx %s %s: %w", d, cur, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: save fx %s: commit: %w", d, err)
	}
	return nil
}

// FXOn returns the rates of the given date or, if none were saved for it,
// of the latest earlier date that has rates. It also returns the date the
// rates belong to. ErrNotFound means no rates on or before date.
func (s *Store) FXOn(date time.Time) (map[string]float64, time.Time, error) {
	d := date.UTC().Format(dateLayout)
	var eff string
	if err := s.DB.QueryRow(`SELECT COALESCE(MAX(date), '') FROM fx_rates WHERE date <= ?`, d).Scan(&eff); err != nil {
		return nil, time.Time{}, fmt.Errorf("store: fx on %s: %w", d, err)
	}
	if eff == "" {
		return nil, time.Time{}, ErrNotFound
	}
	rows, err := s.DB.Query(`SELECT currency, per_usd FROM fx_rates WHERE date = ?`, eff)
	if err != nil {
		return nil, time.Time{}, fmt.Errorf("store: fx on %s: %w", d, err)
	}
	defer rows.Close()
	out := map[string]float64{}
	for rows.Next() {
		var cur string
		var rate float64
		if err := rows.Scan(&cur, &rate); err != nil {
			return nil, time.Time{}, fmt.Errorf("store: fx on %s: %w", d, err)
		}
		out[cur] = rate
	}
	if err := rows.Err(); err != nil {
		return nil, time.Time{}, fmt.Errorf("store: fx on %s: %w", d, err)
	}
	t, err := time.Parse(dateLayout, eff)
	return out, t, err
}
