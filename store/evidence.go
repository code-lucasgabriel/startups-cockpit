package store

import (
	"database/sql"
	"fmt"

	"github.com/code-lucasgabriel/startups-cockpit/model"
)

// AddEvidence records a practice result and returns its id.
func (s *Store) AddEvidence(e model.Evidence) (int64, error) {
	if e.TrackID == "" || e.ItemID == "" {
		return 0, fmt.Errorf("store: add evidence: track and item ids are required")
	}
	r, err := s.DB.Exec(`
INSERT INTO evidence (track_id, item_id, at, minutes, self_score, link, note, next_review, source)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		e.TrackID, e.ItemID, fmtTime(e.At), e.Minutes, e.SelfScore, e.Link, e.Note, nullTime(e.NextReview), e.Source)
	if err != nil {
		return 0, fmt.Errorf("store: add evidence: %w", err)
	}
	return r.LastInsertId()
}

// ListEvidence returns the evidence of a track ("" for every track), oldest
// first.
func (s *Store) ListEvidence(trackID string) ([]model.Evidence, error) {
	q := `SELECT id, track_id, item_id, at, minutes, self_score, link, note, next_review, source FROM evidence`
	var args []any
	if trackID != "" {
		q += ` WHERE track_id = ?`
		args = append(args, trackID)
	}
	rows, err := s.DB.Query(q+` ORDER BY at, id`, args...)
	if err != nil {
		return nil, fmt.Errorf("store: list evidence: %w", err)
	}
	defer rows.Close()
	var out []model.Evidence
	for rows.Next() {
		var e model.Evidence
		var at string
		var next sql.NullString
		if err := rows.Scan(&e.ID, &e.TrackID, &e.ItemID, &at, &e.Minutes, &e.SelfScore, &e.Link, &e.Note, &next, &e.Source); err != nil {
			return nil, fmt.Errorf("store: list evidence: %w", err)
		}
		if e.At, err = parseTime(at); err != nil {
			return nil, err
		}
		if e.NextReview, err = parseNullTime(next); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// MergeImported stores imported solves. Each one is kept once per day
// (same source, item and UTC date), so syncing again adds only what is new and never
// drops history the site no longer shows. It returns how many were added.
func (s *Store) MergeImported(es []model.Evidence) (int, error) {
	tx, err := s.DB.Begin()
	if err != nil {
		return 0, fmt.Errorf("store: merge imported: %w", err)
	}
	defer tx.Rollback()
	n := 0
	for _, e := range es {
		if e.Source == "" || e.TrackID == "" || e.ItemID == "" {
			return 0, fmt.Errorf("store: merge imported: source, track and item are required")
		}
		at := fmtTime(e.At)
		r, err := tx.Exec(`
INSERT OR IGNORE INTO evidence (track_id, item_id, at, note, source)
SELECT ?, ?, ?, ?, ?
WHERE NOT EXISTS (SELECT 1 FROM evidence WHERE source = ? AND track_id = ? AND item_id = ? AND substr(at, 1, 10) = ?)`,
			e.TrackID, e.ItemID, at, e.Note, e.Source, e.Source, e.TrackID, e.ItemID, at[:10])
		if err != nil {
			return 0, fmt.Errorf("store: merge imported: %w", err)
		}
		k, _ := r.RowsAffected()
		n += int(k)
	}
	return n, tx.Commit()
}

// ImportedItems returns the items of a track that already have evidence
// imported from source.
func (s *Store) ImportedItems(source, trackID string) (map[string]bool, error) {
	rows, err := s.DB.Query(`SELECT DISTINCT item_id FROM evidence WHERE source = ? AND track_id = ?`, source, trackID)
	if err != nil {
		return nil, fmt.Errorf("store: imported items: %w", err)
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("store: imported items: %w", err)
		}
		out[id] = true
	}
	return out, rows.Err()
}
