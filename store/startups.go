package store

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/code-lucasgabriel/startups-cockpit/model"
)

const startupCols = `id, name, domain, domain_sure, brazil, stage, amount, investors, headline, news_url, outlet,
	round_at, emails, careers_url, linkedin, ats, ats_slug, checked_at, check_error, status, notes, contacted_at, first_seen`

// SaveRound records a startup found in the news. A new startup is inserted
// with status "new". For a known one only the round fields change (when the
// news is newer), so what the user set (domain, status, notes) and the
// contacts already found are kept.
func (s *Store) SaveRound(r model.Startup) (isNew bool, err error) {
	if r.ID == "" || r.Name == "" {
		return false, errors.New("store: save round: empty id or name")
	}
	old, err := s.GetStartup(r.ID)
	if errors.Is(err, ErrNotFound) {
		if r.Status == "" {
			r.Status = model.LeadNew
		}
		return true, s.putStartup(r)
	}
	if err != nil {
		return false, err
	}
	if !r.RoundAt.After(old.RoundAt) {
		old.Brazil = old.Brazil || r.Brazil
		for _, inv := range r.Investors {
			old.Investors = appendNew(old.Investors, inv)
		}
		return false, s.putStartup(old)
	}
	old.Stage, old.Amount, old.Headline, old.NewsURL, old.Outlet, old.RoundAt =
		r.Stage, r.Amount, r.Headline, r.NewsURL, r.Outlet, r.RoundAt
	old.Brazil = old.Brazil || r.Brazil
	for _, inv := range r.Investors {
		old.Investors = appendNew(old.Investors, inv)
	}
	return false, s.putStartup(old)
}

func appendNew(list []string, v string) []string {
	for _, x := range list {
		if x == v {
			return list
		}
	}
	return append(list, v)
}

// PutStartup writes every field of a startup.
func (s *Store) PutStartup(r model.Startup) error {
	if r.ID == "" || r.Name == "" {
		return errors.New("store: put startup: empty id or name")
	}
	return s.putStartup(r)
}

func (s *Store) putStartup(r model.Startup) error {
	inv, err := toJSON(r.Investors)
	if err != nil {
		return err
	}
	emails, err := toJSON(r.Emails)
	if err != nil {
		return err
	}
	if r.FirstSeen.IsZero() {
		r.FirstSeen = time.Now()
	}
	if r.Status == "" {
		r.Status = model.LeadNew
	}
	_, err = s.DB.Exec(`INSERT INTO startups (`+startupCols+`) VALUES (`+placeholders(23)+`)
ON CONFLICT(id) DO UPDATE SET name=excluded.name, domain=excluded.domain, domain_sure=excluded.domain_sure,
	brazil=excluded.brazil, stage=excluded.stage, amount=excluded.amount, investors=excluded.investors,
	headline=excluded.headline, news_url=excluded.news_url, outlet=excluded.outlet, round_at=excluded.round_at,
	emails=excluded.emails, careers_url=excluded.careers_url, linkedin=excluded.linkedin, ats=excluded.ats,
	ats_slug=excluded.ats_slug, checked_at=excluded.checked_at, check_error=excluded.check_error,
	status=excluded.status, notes=excluded.notes, contacted_at=excluded.contacted_at`,
		r.ID, r.Name, r.Domain, r.DomainSure, r.Brazil, r.Stage, r.Amount, inv, r.Headline, r.NewsURL, r.Outlet,
		nullTime(r.RoundAt), emails, r.CareersURL, r.LinkedIn, r.ATS, r.ATSSlug, nullTime(r.CheckedAt), r.CheckError,
		r.Status, r.Notes, nullTime(r.ContactedAt), fmtTime(r.FirstSeen))
	if err != nil {
		return fmt.Errorf("store: put startup %s: %w", r.ID, err)
	}
	return nil
}

// GetStartup returns one startup or ErrNotFound.
func (s *Store) GetStartup(id string) (model.Startup, error) {
	r, err := scanStartup(s.DB.QueryRow(`SELECT `+startupCols+` FROM startups WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return r, ErrNotFound
	}
	return r, err
}

// ListStartups returns every startup, most recent round first.
func (s *Store) ListStartups() ([]model.Startup, error) {
	rows, err := s.DB.Query(`SELECT ` + startupCols + ` FROM startups ORDER BY round_at DESC, id`)
	if err != nil {
		return nil, fmt.Errorf("store: list startups: %w", err)
	}
	defer rows.Close()
	var out []model.Startup
	for rows.Next() {
		r, err := scanStartup(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// StartupsToCheck returns up to limit startups whose site was never read,
// or was last read before since, never-read first.
func (s *Store) StartupsToCheck(since time.Time, limit int) ([]model.Startup, error) {
	rows, err := s.DB.Query(`SELECT `+startupCols+` FROM startups
WHERE status != ? AND (checked_at IS NULL OR checked_at < ?)
ORDER BY checked_at IS NOT NULL, round_at DESC LIMIT ?`, model.LeadDiscarded, fmtTime(since), limit)
	if err != nil {
		return nil, fmt.Errorf("store: startups to check: %w", err)
	}
	defer rows.Close()
	var out []model.Startup
	for rows.Next() {
		r, err := scanStartup(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func scanStartup(sc rowScanner) (model.Startup, error) {
	var r model.Startup
	var inv, emails string
	var roundAt, checkedAt, contactedAt sql.NullString
	var firstSeen string
	err := sc.Scan(&r.ID, &r.Name, &r.Domain, &r.DomainSure, &r.Brazil, &r.Stage, &r.Amount, &inv, &r.Headline,
		&r.NewsURL, &r.Outlet, &roundAt, &emails, &r.CareersURL, &r.LinkedIn, &r.ATS, &r.ATSSlug, &checkedAt,
		&r.CheckError, &r.Status, &r.Notes, &contactedAt, &firstSeen)
	if err != nil {
		return r, err
	}
	if err := fromJSON(inv, &r.Investors); err != nil {
		return r, err
	}
	if err := fromJSON(emails, &r.Emails); err != nil {
		return r, err
	}
	for _, t := range []struct {
		dst *time.Time
		src sql.NullString
	}{{&r.RoundAt, roundAt}, {&r.CheckedAt, checkedAt}, {&r.ContactedAt, contactedAt}} {
		v, err := parseNullTime(t.src)
		if err != nil {
			return r, err
		}
		*t.dst = v
	}
	fs, err := parseTime(firstSeen)
	r.FirstSeen = fs
	return r, err
}
