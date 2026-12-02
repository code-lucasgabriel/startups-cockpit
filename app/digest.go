package app

import (
	"bytes"
	"errors"
	"fmt"
	"html/template"
	"strings"
	"time"

	"github.com/code-lucasgabriel/startups-cockpit/model"
	"github.com/code-lucasgabriel/startups-cockpit/notify"
	"github.com/code-lucasgabriel/startups-cockpit/pipeline"
	"github.com/code-lucasgabriel/startups-cockpit/score"
	"github.com/code-lucasgabriel/startups-cockpit/store"
	"github.com/code-lucasgabriel/startups-cockpit/tracks"
)

// DigestMaxJobs is how many jobs the digest lists; the rest are counted.
const DigestMaxJobs = 20

// DigestJob is one new eligible job in the digest.
type DigestJob struct {
	JobID          string
	Company        string
	Title          string
	URL            string
	Fit            int
	Readiness      int
	BiggestGap     string // track id
	BiggestGapName string // track display name
	Decision       string
	DecisionLabel  string
	Eligibility    model.Eligibility
	VerifyLocation bool
	Summary        string
}

// SourceAlert is a source whose last run failed or found no jobs.
type SourceAlert struct {
	Source          string
	LastFinished    time.Time
	LastFound       int
	ConsecutiveZero int
	LastError       string
}

// DigestFollowUp is a follow-up with the job it refers to.
type DigestFollowUp struct {
	pipeline.FollowUp
	Company string
	Title   string
}

// Digest is the daily summary: new eligible jobs ordered by fit, source
// alerts, follow-ups and the practice status.
type Digest struct {
	Since      time.Time
	Generated  time.Time
	Jobs       []DigestJob // at most DigestMaxJobs, best fit first
	TotalJobs  int         // every new eligible job, listed or not
	Alerts     []SourceAlert
	FollowUps  []DigestFollowUp
	DueReviews int
	Streak     int
}

// Empty reports whether the digest has nothing worth sending.
func (d Digest) Empty() bool {
	return d.TotalJobs == 0 && len(d.Alerts) == 0 && len(d.FollowUps) == 0
}

// DigestSince returns the default start of the next digest: just after the
// last digest sent (jobs it already listed were first seen at or before
// it), or 24 hours ago if none was.
func (a *App) DigestSince() (time.Time, error) {
	last, err := a.LastDigest()
	if err != nil {
		return time.Time{}, err
	}
	if last.IsZero() {
		return a.now().Add(-24 * time.Hour), nil
	}
	return last.Add(time.Nanosecond), nil
}

// Digest builds the digest of jobs first seen at or after since. A zero
// since uses DigestSince.
func (a *App) Digest(since time.Time) (Digest, error) {
	var err error
	if since.IsZero() {
		if since, err = a.DigestSince(); err != nil {
			return Digest{}, err
		}
	}
	now := a.now()
	d := Digest{Since: since, Generated: now}

	items, err := a.Store.Feed(store.FeedFilter{NewSince: since})
	if err != nil {
		return d, err
	}
	d.TotalJobs = len(items)
	for i, it := range items {
		if i == DigestMaxJobs {
			break
		}
		d.Jobs = append(d.Jobs, a.digestJob(it))
	}

	if d.Alerts, err = a.Alerts(); err != nil {
		return d, err
	}
	if d.FollowUps, err = a.FollowUps(); err != nil {
		return d, err
	}
	ev, err := a.evidence()
	if err != nil {
		return d, err
	}
	d.DueReviews = len(tracks.DailySession(a.Tracks, ev, a.nowIn()).Reviews)
	d.Streak = a.streak(ev)
	return d, nil
}

func (a *App) digestJob(it store.FeedItem) DigestJob {
	return DigestJob{
		JobID:          it.Job.ID,
		Company:        it.Job.Company,
		Title:          it.Job.Title,
		URL:            it.Job.URL,
		Fit:            it.Score.Fit,
		Readiness:      it.Score.Readiness,
		BiggestGap:     it.Score.BiggestGap,
		BiggestGapName: a.TrackName(it.Score.BiggestGap),
		Decision:       a.Decide(it.Score),
		DecisionLabel:  score.DecisionLabel(a.Decide(it.Score)),
		Eligibility:    it.Job.BrazilEligible,
		VerifyLocation: it.Score.VerifyLocation,
		Summary:        it.Score.Breakdown.Summary,
	}
}

// TrackName returns a track's display name, or the id when unknown.
func (a *App) TrackName(id string) string {
	if t, ok := a.Tracks[id]; ok && t.Name != "" {
		return t.Name
	}
	return id
}

// Alerts returns the sources whose last run failed or found no jobs (plan
// section 15). Sources disabled in the config are left out.
func (a *App) Alerts() ([]SourceAlert, error) {
	health, err := a.Store.SourceHealth()
	if err != nil {
		return nil, err
	}
	disabled := map[string]bool{}
	for _, s := range a.Config.Sources {
		if !s.Enabled {
			disabled[s.Name] = true
		}
	}
	for _, s := range a.Config.Sources {
		if s.Enabled {
			delete(disabled, s.Name)
		}
	}
	var out []SourceAlert
	for _, h := range health {
		if disabled[h.Source] || (h.Healthy && h.ConsecutiveZero == 0) {
			continue
		}
		out = append(out, SourceAlert{
			Source:          h.Source,
			LastFinished:    h.LastFinished,
			LastFound:       h.LastFound,
			ConsecutiveZero: h.ConsecutiveZero,
			LastError:       h.LastError,
		})
	}
	return out, nil
}

// FollowUps lists the applications waiting too long for an answer, with
// their job.
func (a *App) FollowUps() ([]DigestFollowUp, error) {
	apps, err := a.Store.ListApplications()
	if err != nil {
		return nil, err
	}
	var out []DigestFollowUp
	for _, f := range pipeline.FollowUps(apps, a.now(), 0) {
		item := DigestFollowUp{FollowUp: f}
		j, err := a.Store.GetJob(f.JobID)
		switch {
		case err == nil:
			item.Company, item.Title = j.Company, j.Title
		case !errors.Is(err, store.ErrNotFound):
			return nil, err
		}
		out = append(out, item)
	}
	return out, nil
}

// CountingEvidence keeps the evidence that counts under its track's rule.
func (a *App) CountingEvidence(ev []model.Evidence) []model.Evidence {
	var out []model.Evidence
	for _, e := range ev {
		t, ok := a.Tracks[e.TrackID]
		if !ok {
			continue
		}
		item, ok := t.Item(e.ItemID)
		if ok && tracks.Counts(t, item, e) {
			out = append(out, e)
		}
	}
	return out
}

func (a *App) streak(ev []model.Evidence) int {
	return tracks.Streak(a.CountingEvidence(ev), a.nowIn(), a.Location())
}

// Streak returns the current practice streak in days.
func (a *App) Streak() (int, error) {
	ev, err := a.evidence()
	if err != nil {
		return 0, err
	}
	return a.streak(ev), nil
}

// Message turns the digest into a notification.
func (d Digest) Message() notify.Message {
	return notify.Message{Subject: d.Subject(), Text: d.Text(), HTML: d.HTML()}
}

// Subject is the notification subject.
func (d Digest) Subject() string {
	return fmt.Sprintf("Cockpit: %s desde %s", plural(d.TotalJobs, "vaga nova elegível", "vagas novas elegíveis"), d.Since.Format("02/01 15:04"))
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

// Text renders the digest as plain text, in Portuguese.
func (d Digest) Text() string {
	var b strings.Builder
	fmt.Fprintf(&b, "Resumo do cockpit, %s\n", d.Generated.Format("02/01/2006 15:04"))
	fmt.Fprintf(&b, "%s desde %s\n", plural(d.TotalJobs, "vaga nova elegível", "vagas novas elegíveis"), d.Since.Format("02/01/2006 15:04"))
	for i, j := range d.Jobs {
		fmt.Fprintf(&b, "\n%d. %s, %s\n", i+1, j.Title, j.Company)
		fmt.Fprintf(&b, "   fit %d · prontidão %d · %s\n", j.Fit, j.Readiness, j.DecisionLabel)
		if j.BiggestGap != "" {
			fmt.Fprintf(&b, "   maior lacuna: %s\n", j.BiggestGapName)
		}
		if j.VerifyLocation {
			b.WriteString("   [verificar local]\n")
		}
		if j.Summary != "" {
			fmt.Fprintf(&b, "   %s\n", j.Summary)
		}
		if j.URL != "" {
			fmt.Fprintf(&b, "   %s\n", j.URL)
		}
	}
	if more := d.TotalJobs - len(d.Jobs); more > 0 {
		fmt.Fprintf(&b, "\n... e mais %d no feed (cockpit feed).\n", more)
	}
	if len(d.Alerts) > 0 {
		b.WriteString("\nFontes com problema\n")
		for _, al := range d.Alerts {
			fmt.Fprintf(&b, "- %s\n", al.Line())
		}
	}
	if len(d.FollowUps) > 0 {
		b.WriteString("\nFollow-ups\n")
		for _, f := range d.FollowUps {
			fmt.Fprintf(&b, "- %s\n", f.Line())
		}
	}
	fmt.Fprintf(&b, "\nTrilhas: %s pendentes · sequência de %s\n",
		plural(d.DueReviews, "revisão", "revisões"), plural(d.Streak, "dia", "dias"))
	return b.String()
}

// Line describes the alert in one line.
func (al SourceAlert) Line() string {
	var parts []string
	if al.ConsecutiveZero > 0 {
		parts = append(parts, fmt.Sprintf("0 vagas em %s", plural(al.ConsecutiveZero, "coleta seguida", "coletas seguidas")))
	}
	if al.LastError != "" {
		parts = append(parts, "erro: "+truncate(al.LastError, 200))
	}
	if len(parts) == 0 {
		parts = append(parts, "não saudável")
	}
	return al.Source + ": " + strings.Join(parts, "; ")
}

// Line describes the follow-up in one line.
func (f DigestFollowUp) Line() string {
	what := f.JobID
	if f.Title != "" {
		what = f.Title
		if f.Company != "" {
			what += ", " + f.Company
		}
	}
	return what + ": " + f.Message
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

var digestHTML = template.Must(template.New("digest").Parse(`<!DOCTYPE html>
<html lang="pt-BR"><head><meta charset="utf-8"><title>{{.Subject}}</title></head>
<body style="font-family: sans-serif; max-width: 720px">
<h2>Resumo do cockpit</h2>
<p>{{.TotalJobs}} vaga(s) nova(s) elegível(is) desde {{.Since.Format "02/01/2006 15:04"}}.</p>
{{if .Jobs}}<table cellpadding="6" style="border-collapse: collapse">
<tr><th align="left">Fit</th><th align="left">Prontidão</th><th align="left">Vaga</th><th align="left">Decisão</th></tr>
{{range .Jobs}}<tr style="border-top: 1px solid #ddd">
<td><b>{{.Fit}}</b></td><td>{{.Readiness}}</td>
<td><a href="{{.URL}}">{{.Title}}</a><br>{{.Company}}{{if .VerifyLocation}} <span style="color: #b45309">[verificar local]</span>{{end}}
{{if .Summary}}<br><small>{{.Summary}}</small>{{end}}</td>
<td>{{.DecisionLabel}}{{if .BiggestGap}}<br><small>maior lacuna: {{.BiggestGapName}}</small>{{end}}</td>
</tr>
{{end}}</table>{{end}}
{{if gt .More 0}}<p>... e mais {{.More}} no feed.</p>{{end}}
{{if .Alerts}}<h3>Fontes com problema</h3><ul>{{range .Alerts}}<li>{{.Line}}</li>{{end}}</ul>{{end}}
{{if .FollowUps}}<h3>Follow-ups</h3><ul>{{range .FollowUps}}<li>{{.Line}}</li>{{end}}</ul>{{end}}
<p>Trilhas: {{.DueReviews}} revisão(ões) pendente(s) · sequência de {{.Streak}} dia(s).</p>
</body></html>
`))

// HTML renders the digest as a simple HTML e-mail body.
func (d Digest) HTML() string {
	var b bytes.Buffer
	data := struct {
		Digest
		Subject string
		More    int
	}{d, d.Subject(), d.TotalJobs - len(d.Jobs)}
	if err := digestHTML.Execute(&b, data); err != nil {
		return "<pre>" + template.HTMLEscapeString(d.Text()) + "</pre>"
	}
	return b.String()
}
