package store

import (
	"database/sql"
	"errors"
	"fmt"

	"github.com/code-lucasgabriel/startups-cockpit/model"
)

// ATSFilter selects companies by whether their ATS is known.
type ATSFilter int

const (
	AnyATS     ATSFilter = iota // every company
	WithATS                     // ATS detected
	WithoutATS                  // ATS not detected yet
)

// UpsertCompany inserts c or replaces the stored company with the same ID.
func (s *Store) UpsertCompany(c model.Company) error {
	if c.ID == "" {
		return errors.New("store: company without id")
	}
	tags, err := toJSON(c.Tags)
	if err != nil {
		return err
	}
	_, err = s.DB.Exec(`
INSERT INTO companies (id, name, domain, ats, ats_slug, tags, source)
VALUES (?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET
	name = excluded.name, domain = excluded.domain, ats = excluded.ats,
	ats_slug = excluded.ats_slug, tags = excluded.tags, source = excluded.source`,
		c.ID, c.Name, c.Domain, c.ATS, c.ATSSlug, tags, c.Source)
	if err != nil {
		return fmt.Errorf("store: upsert company %s: %w", c.ID, err)
	}
	return nil
}

const companyCols = `id, name, domain, ats, ats_slug, tags, source`

func scanCompany(r rowScanner) (model.Company, error) {
	var c model.Company
	var tags string
	if err := r.Scan(&c.ID, &c.Name, &c.Domain, &c.ATS, &c.ATSSlug, &tags, &c.Source); err != nil {
		return c, err
	}
	return c, fromJSON(tags, &c.Tags)
}

// GetCompany returns the company with the given id, or ErrNotFound.
func (s *Store) GetCompany(id string) (model.Company, error) {
	c, err := scanCompany(s.DB.QueryRow(`SELECT `+companyCols+` FROM companies WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return c, ErrNotFound
	}
	if err != nil {
		return c, fmt.Errorf("store: get company %s: %w", id, err)
	}
	return c, nil
}

func atsWhere(f ATSFilter) string {
	switch f {
	case WithATS:
		return ` WHERE ats <> ''`
	case WithoutATS:
		return ` WHERE ats = ''`
	default:
		return ``
	}
}

// ListCompanies returns the companies matching f, ordered by id.
func (s *Store) ListCompanies(f ATSFilter) ([]model.Company, error) {
	rows, err := s.DB.Query(`SELECT ` + companyCols + ` FROM companies` + atsWhere(f) + ` ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("store: list companies: %w", err)
	}
	defer rows.Close()
	var out []model.Company
	for rows.Next() {
		c, err := scanCompany(rows)
		if err != nil {
			return nil, fmt.Errorf("store: list companies: %w", err)
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// CountCompanies returns how many companies match f.
func (s *Store) CountCompanies(f ATSFilter) (int, error) {
	var n int
	if err := s.DB.QueryRow(`SELECT COUNT(*) FROM companies` + atsWhere(f)).Scan(&n); err != nil {
		return 0, fmt.Errorf("store: count companies: %w", err)
	}
	return n, nil
}
