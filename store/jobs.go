package store

import (
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
	"unicode"

	"github.com/code-lucasgabriel/startups-cockpit/model"
)

// UpsertResult summarizes an UpsertJobs call.
type UpsertResult struct {
	New        int      // jobs stored for the first time
	Updated    int      // jobs matched by their own id (seen again)
	Duplicates int      // jobs matched to a different stored job by URL or dedup key
	NewIDs     []string // ids of the new jobs, in input order
}

// JobFilter narrows ListJobs. Zero values mean "no filter".
type JobFilter struct {
	Since       time.Time // first_seen >= Since
	Sources     []string
	Families    []string
	Eligible    []model.Eligibility
	IncludeGone bool
	Limit       int
}

// idQueryKeys are query parameters that identify a job on some boards (for
// example Greenhouse embeds use ?gh_jid=123 on the company's own careers
// page). CanonicalURL keeps them so that distinct jobs do not collapse.
var idQueryKeys = []string{"id", "gh_jid", "ashby_jid", "lever_id", "jobid", "job_id", "jid"}

// CanonicalURL lowercases scheme and host and drops the query, fragment and
// trailing slash, so that tracking parameters do not hide duplicates. Query
// parameters that identify the job (see idQueryKeys) are kept. It returns ""
// when raw is not an absolute URL.
func CanonicalURL(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return ""
	}
	q := url.Values{}
	for k, vs := range u.Query() {
		for _, idk := range idQueryKeys {
			if strings.EqualFold(k, idk) && len(vs) > 0 && vs[0] != "" {
				q.Set(idk, vs[0])
			}
		}
	}
	out := strings.ToLower(u.Scheme) + "://" + strings.ToLower(u.Host) + strings.TrimRight(u.EscapedPath(), "/")
	if len(q) > 0 {
		out += "?" + q.Encode()
	}
	return out
}

// NormalizeTitle lowercases s, turns punctuation into spaces and collapses
// runs of whitespace.
func NormalizeTitle(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		return ' '
	}, s)
	return strings.Join(strings.Fields(s), " ")
}

// DedupKey identifies "the same job" across sources: company id, normalized
// title and lowercased location. It is "" when company id or title is empty.
func DedupKey(j model.Job) string {
	title := NormalizeTitle(j.Title)
	if j.CompanyID == "" || title == "" {
		return ""
	}
	loc := strings.Join(strings.Fields(strings.ToLower(j.Location)), " ")
	return strings.ToLower(j.CompanyID) + "|" + title + "|" + loc
}

var jobColList = []string{
	"id", "company_id", "company", "title", "url", "location", "family", "seniority",
	"brazil_eligible", "eligibility_evidence", "contract_type", "currency",
	"salary_min_usd_year", "salary_max_usd_year", "skills_required", "skills_nice",
	"tags", "interview_hints", "description", "first_seen", "last_seen", "source",
}

var jobCols = strings.Join(jobColList, ", ")

// jobColsAs returns the job columns qualified with a table alias.
func jobColsAs(alias string) string {
	return alias + "." + strings.Join(jobColList, ", "+alias+".")
}

// jobScan holds scan targets for one job row.
type jobScan struct {
	j                               model.Job
	seniority, elig                 string
	skillsReq, skillsNice, tags, ih string
	firstSeen, lastSeen             string
}

func (js *jobScan) dest() []any {
	j := &js.j
	return []any{
		&j.ID, &j.CompanyID, &j.Company, &j.Title, &j.URL, &j.Location, &j.Family, &js.seniority,
		&js.elig, &j.EligibilityEvidence, &j.ContractType, &j.Currency,
		&j.SalaryMinUSDYear, &j.SalaryMaxUSDYear, &js.skillsReq, &js.skillsNice,
		&js.tags, &js.ih, &j.Description, &js.firstSeen, &js.lastSeen, &j.Source,
	}
}

func (js *jobScan) job() (model.Job, error) {
	j := js.j
	j.Seniority = model.Seniority(js.seniority)
	j.BrazilEligible = model.Eligibility(js.elig)
	for _, f := range []struct {
		s string
		v *[]string
	}{{js.skillsReq, &j.SkillsRequired}, {js.skillsNice, &j.SkillsNice}, {js.tags, &j.Tags}, {js.ih, &j.InterviewHints}} {
		if err := fromJSON(f.s, f.v); err != nil {
			return j, err
		}
	}
	var err error
	if j.FirstSeen, err = parseTime(js.firstSeen); err != nil {
		return j, err
	}
	if j.LastSeen, err = parseTime(js.lastSeen); err != nil {
		return j, err
	}
	return j, nil
}

func scanJob(r rowScanner) (model.Job, error) {
	var js jobScan
	if err := r.Scan(js.dest()...); err != nil {
		return model.Job{}, err
	}
	return js.job()
}

// jobArgs returns the values of the mutable job columns, in the order used by
// insertJob and updateJob.
func jobArgs(j model.Job) ([]any, error) {
	lists := make([]any, 0, 4)
	for _, l := range [][]string{j.SkillsRequired, j.SkillsNice, j.Tags, j.InterviewHints} {
		s, err := toJSON(l)
		if err != nil {
			return nil, err
		}
		lists = append(lists, s)
	}
	elig := j.BrazilEligible
	if elig == "" {
		elig = model.EligibleUnknown
	}
	args := []any{
		j.CompanyID, j.Company, j.Title, j.URL, CanonicalURL(j.URL), DedupKey(j),
		j.Location, j.Family, string(j.Seniority), string(elig), j.EligibilityEvidence,
		j.ContractType, j.Currency, j.SalaryMinUSDYear, j.SalaryMaxUSDYear,
	}
	args = append(args, lists...)
	return append(args, j.Description, j.Source), nil
}

const mutableJobCols = `company_id, company, title, url, canonical_url, dedup_key,
	location, family, seniority, brazil_eligible, eligibility_evidence,
	contract_type, currency, salary_min_usd_year, salary_max_usd_year,
	skills_required, skills_nice, tags, interview_hints, description, source`

func insertJob(tx *sql.Tx, j model.Job, firstSeen, now time.Time) error {
	args, err := jobArgs(j)
	if err != nil {
		return err
	}
	all := append([]any{j.ID}, args...)
	all = append(all, fmtTime(firstSeen), fmtTime(now))
	_, err = tx.Exec(`INSERT INTO jobs (id, `+mutableJobCols+`, first_seen, last_seen)
VALUES (`+placeholders(len(all))+`)`, all...)
	return err
}

// updateJob overwrites the mutable columns of stored job id with j, marks it
// seen at now and clears gone_at. id and first_seen are kept.
func updateJob(tx *sql.Tx, id string, j model.Job, now time.Time) error {
	args, err := jobArgs(j)
	if err != nil {
		return err
	}
	cols := strings.Split(mutableJobCols, ",")
	sets := make([]string, len(cols))
	for i, c := range cols {
		sets[i] = strings.TrimSpace(c) + " = ?"
	}
	args = append(args, fmtTime(now), id)
	_, err = tx.Exec(`UPDATE jobs SET `+strings.Join(sets, ", ")+`, last_seen = ?, gone_at = NULL WHERE id = ?`, args...)
	return err
}

type matchKind int

const (
	matchNone matchKind = iota
	matchID
	matchDup
)

// findExisting looks for a stored job that j duplicates: by id, by an alias
// recorded earlier, by canonical URL, then by dedup key.
func findExisting(tx *sql.Tx, j model.Job) (string, matchKind, error) {
	var id string
	err := tx.QueryRow(`SELECT id FROM jobs WHERE id = ?`, j.ID).Scan(&id)
	if err == nil {
		return id, matchID, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", matchNone, err
	}
	type probe struct{ q, arg string }
	probes := []probe{{`SELECT job_id FROM job_aliases WHERE alias_id = ?`, j.ID}}
	if c := CanonicalURL(j.URL); c != "" {
		probes = append(probes, probe{`SELECT id FROM jobs WHERE canonical_url = ? ORDER BY first_seen, id LIMIT 1`, c})
	}
	if k := DedupKey(j); k != "" {
		probes = append(probes, probe{`SELECT id FROM jobs WHERE dedup_key = ? ORDER BY first_seen, id LIMIT 1`, k})
	}
	for _, p := range probes {
		err := tx.QueryRow(p.q, p.arg).Scan(&id)
		if err == nil {
			return id, matchDup, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return "", matchNone, err
		}
	}
	return "", matchNone, nil
}

// mergeDuplicate fills the empty fields of the stored job with values from
// the duplicate. The stored job's id, source and first_seen win: the first
// source that reported a job owns it.
func mergeDuplicate(old, dup model.Job) model.Job {
	str := func(a *string, b string) {
		if *a == "" {
			*a = b
		}
	}
	list := func(a *[]string, b []string) {
		if len(*a) == 0 {
			*a = b
		}
	}
	m := old
	str(&m.CompanyID, dup.CompanyID)
	str(&m.Company, dup.Company)
	str(&m.Title, dup.Title)
	str(&m.URL, dup.URL)
	str(&m.Location, dup.Location)
	str(&m.Family, dup.Family)
	str(&m.EligibilityEvidence, dup.EligibilityEvidence)
	str(&m.ContractType, dup.ContractType)
	str(&m.Currency, dup.Currency)
	str(&m.Description, dup.Description)
	if m.Seniority == "" {
		m.Seniority = dup.Seniority
	}
	if (m.BrazilEligible == "" || m.BrazilEligible == model.EligibleUnknown) && dup.BrazilEligible != "" {
		m.BrazilEligible = dup.BrazilEligible
		m.EligibilityEvidence = dup.EligibilityEvidence
	}
	if m.SalaryMinUSDYear == 0 && m.SalaryMaxUSDYear == 0 {
		m.SalaryMinUSDYear, m.SalaryMaxUSDYear = dup.SalaryMinUSDYear, dup.SalaryMaxUSDYear
	}
	list(&m.SkillsRequired, dup.SkillsRequired)
	list(&m.SkillsNice, dup.SkillsNice)
	list(&m.Tags, dup.Tags)
	list(&m.InterviewHints, dup.InterviewHints)
	return m
}

// UpsertJobs stores a batch of normalized jobs in one transaction.
//
// A job matching a stored one by id is updated in place (Updated). A job
// matching a different stored job by canonical URL or dedup key is merged
// into it (Duplicates): the stored id, source and first_seen are kept, empty
// fields are filled from the duplicate, and the duplicate's id is recorded as
// an alias. Either way last_seen becomes now and gone_at is cleared. Other
// jobs are inserted (New) with first_seen = j.FirstSeen, or now if zero.
func (s *Store) UpsertJobs(jobs []model.Job, now time.Time) (UpsertResult, error) {
	var res UpsertResult
	tx, err := s.DB.Begin()
	if err != nil {
		return res, fmt.Errorf("store: upsert jobs: %w", err)
	}
	defer rollback(tx)
	for _, j := range jobs {
		if j.ID == "" {
			return UpsertResult{}, fmt.Errorf("store: upsert jobs: job %q without id", j.Title)
		}
		id, kind, err := findExisting(tx, j)
		if err != nil {
			return UpsertResult{}, fmt.Errorf("store: upsert job %s: %w", j.ID, err)
		}
		switch kind {
		case matchNone:
			first := j.FirstSeen
			if first.IsZero() {
				first = now
			}
			err = insertJob(tx, j, first, now)
			res.New++
			res.NewIDs = append(res.NewIDs, j.ID)
		case matchID:
			err = updateJob(tx, id, j, now)
			res.Updated++
		case matchDup:
			var old model.Job
			old, err = scanJob(tx.QueryRow(`SELECT `+jobCols+` FROM jobs WHERE id = ?`, id))
			if err == nil {
				err = updateJob(tx, id, mergeDuplicate(old, j), now)
			}
			if err == nil {
				_, err = tx.Exec(`INSERT INTO job_aliases (alias_id, job_id) VALUES (?, ?)
ON CONFLICT(alias_id) DO UPDATE SET job_id = excluded.job_id`, j.ID, id)
			}
			res.Duplicates++
		}
		if err != nil {
			return UpsertResult{}, fmt.Errorf("store: upsert job %s: %w", j.ID, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return UpsertResult{}, fmt.Errorf("store: upsert jobs: commit: %w", err)
	}
	return res, nil
}

// MarkGone sets gone_at = now on the jobs of source that are not in seenIDs
// (directly or through an alias) and are not gone already. It returns how
// many jobs it marked.
//
// An empty seenIDs is treated as a failed or broken run and marks nothing:
// a source returning zero jobs is an alert (see SourceHealth), not proof
// that every job closed.
func (s *Store) MarkGone(source string, seenIDs []string, now time.Time) (int, error) {
	if len(seenIDs) == 0 {
		return 0, nil
	}
	ids, err := toJSON(seenIDs)
	if err != nil {
		return 0, err
	}
	r, err := s.DB.Exec(`
UPDATE jobs SET gone_at = ?
WHERE source = ? AND gone_at IS NULL
	AND id NOT IN (SELECT value FROM json_each(?))
	AND id NOT IN (SELECT job_id FROM job_aliases WHERE alias_id IN (SELECT value FROM json_each(?)))`,
		fmtTime(now), source, ids, ids)
	if err != nil {
		return 0, fmt.Errorf("store: mark gone %s: %w", source, err)
	}
	n, err := r.RowsAffected()
	return int(n), err
}

// GetJob returns the job with the given id (or alias id), or ErrNotFound.
func (s *Store) GetJob(id string) (model.Job, error) {
	j, err := scanJob(s.DB.QueryRow(`SELECT `+jobCols+` FROM jobs
WHERE id = COALESCE((SELECT job_id FROM job_aliases WHERE alias_id = ?1), ?1)`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return j, ErrNotFound
	}
	if err != nil {
		return j, fmt.Errorf("store: get job %s: %w", id, err)
	}
	return j, nil
}

// GoneAt returns when the job was marked gone, or the zero time if it is
// still open.
func (s *Store) GoneAt(id string) (time.Time, error) {
	var g sql.NullString
	err := s.DB.QueryRow(`SELECT gone_at FROM jobs WHERE id = ?`, id).Scan(&g)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, ErrNotFound
	}
	if err != nil {
		return time.Time{}, fmt.Errorf("store: gone_at %s: %w", id, err)
	}
	return parseNullTime(g)
}

// inClause appends "AND col IN (?, ...)" for vals to where and args.
func inClause[T ~string](where []string, args []any, col string, vals []T) ([]string, []any) {
	if len(vals) == 0 {
		return where, args
	}
	where = append(where, col+" IN ("+placeholders(len(vals))+")")
	for _, v := range vals {
		args = append(args, string(v))
	}
	return where, args
}

// ListJobs returns the jobs matching f, newest first_seen first.
func (s *Store) ListJobs(f JobFilter) ([]model.Job, error) {
	var where []string
	var args []any
	if !f.Since.IsZero() {
		where = append(where, "first_seen >= ?")
		args = append(args, fmtTime(f.Since))
	}
	where, args = inClause(where, args, "source", f.Sources)
	where, args = inClause(where, args, "family", f.Families)
	where, args = inClause(where, args, "brazil_eligible", f.Eligible)
	if !f.IncludeGone {
		where = append(where, "gone_at IS NULL")
	}
	q := `SELECT ` + jobCols + ` FROM jobs`
	if len(where) > 0 {
		q += " WHERE " + strings.Join(where, " AND ")
	}
	q += " ORDER BY first_seen DESC, id"
	if f.Limit > 0 {
		q += " LIMIT ?"
		args = append(args, f.Limit)
	}
	rows, err := s.DB.Query(q, args...)
	if err != nil {
		return nil, fmt.Errorf("store: list jobs: %w", err)
	}
	defer rows.Close()
	var out []model.Job
	for rows.Next() {
		j, err := scanJob(rows)
		if err != nil {
			return nil, fmt.Errorf("store: list jobs: %w", err)
		}
		out = append(out, j)
	}
	return out, rows.Err()
}

// EligibilityStats counts jobs first seen at or after since by Brazil
// eligibility. Empty or unrecognized values count as unknown.
func (s *Store) EligibilityStats(since time.Time) (yes, no, unknown int, err error) {
	rows, err := s.DB.Query(`SELECT brazil_eligible, COUNT(*) FROM jobs WHERE first_seen >= ? GROUP BY brazil_eligible`, fmtTime(since))
	if err != nil {
		return 0, 0, 0, fmt.Errorf("store: eligibility stats: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var e string
		var n int
		if err := rows.Scan(&e, &n); err != nil {
			return 0, 0, 0, fmt.Errorf("store: eligibility stats: %w", err)
		}
		switch model.Eligibility(e) {
		case model.EligibleYes:
			yes += n
		case model.EligibleNo:
			no += n
		default:
			unknown += n
		}
	}
	return yes, no, unknown, rows.Err()
}
