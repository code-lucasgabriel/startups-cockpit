// Package rounds finds startups that raised a recent round (pre-seed, seed,
// series A) in Brazilian tech news, and the contacts their own sites
// publish, so the user can write to them directly: a startup that just
// raised is the likeliest to be hiring.
//
// Rounds come from the Google News RSS search, which needs no key; its terms
// allow use in a personal feed reader, which is what this tool is. Nothing is
// sent to anyone: the cockpit only drafts the email.
package rounds

import (
	"context"
	"encoding/xml"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/code-lucasgabriel/startups-cockpit/collectors"
	"github.com/code-lucasgabriel/startups-cockpit/model"
)

// Stages a headline can name.
const (
	StagePreSeed = "pre-seed"
	StageSeed    = "seed"
	StageSeriesA = "series-a"
	stageLater   = "later" // série B and beyond: dropped
)

// DefaultFunds are early-stage funds active in Brazil whose investments are
// tracked by name.
var DefaultFunds = []string{
	"Norte Ventures", "NXTP", "Valor Capital", "Canastra", "monashees", "Kaszek",
	"Astella", "Maya Capital", "Upload Ventures", "Big Bets", "Bossa Invest",
	"Caravela", "Atlantico", "ONEVC", "Alexia Ventures", "Domo.VC", "Igah",
}

// DefaultStages are the rounds kept when the config names none.
var DefaultStages = []string{StagePreSeed, StageSeed, StageSeriesA}

// NewsBaseURL is the Google News RSS search endpoint.
const NewsBaseURL = "https://news.google.com/rss/search"

// Search finds rounds in the news.
type Search struct {
	Client  *collectors.Client
	BaseURL string   // default NewsBaseURL
	Funds   []string // tracked funds; default DefaultFunds
	Stages  []string // kept stages; default DefaultStages
	Days    int      // how far back; default 120
	Queries []string // extra search terms, added to the built-in ones
}

func (s *Search) funds() []string {
	if len(s.Funds) > 0 {
		return s.Funds
	}
	return DefaultFunds
}

func (s *Search) days() int {
	if s.Days > 0 {
		return s.Days
	}
	return 120
}

// queries builds the search terms: one per fund, a few generic ones about
// early rounds in Brazil, then the extra ones.
func (s *Search) queries() []string {
	when := fmt.Sprintf(" when:%dd", s.days())
	var q []string
	for _, f := range s.funds() {
		q = append(q, `"`+f+`" (seed OR "pré-seed" OR rodada OR aporte OR capta OR investe)`+when)
	}
	q = append(q,
		`"rodada seed"`+when,
		`"rodada pré-seed"`+when,
		`startup capta seed`+when,
		`"rodada anjo" startup`+when,
		`startup "série A" capta`+when,
	)
	for _, e := range s.Queries {
		if e = strings.TrimSpace(e); e != "" {
			q = append(q, e+when)
		}
	}
	return q
}

type rssFeed struct {
	Items []rssItem `xml:"channel>item"`
}

type rssItem struct {
	Title   string `xml:"title"`
	Link    string `xml:"link"`
	PubDate string `xml:"pubDate"`
	Source  string `xml:"source"`
}

// Find runs every query and returns the startups found, one per company
// (its most recent round), newest first. A query that fails is reported in
// errs and the others still run.
func (s *Search) Find(ctx context.Context) (found []model.Startup, errs []error) {
	base := s.BaseURL
	if base == "" {
		base = NewsBaseURL
	}
	stages := s.Stages
	if len(stages) == 0 {
		stages = DefaultStages
	}
	byID := map[string]model.Startup{}
	for _, q := range s.queries() {
		if ctx.Err() != nil {
			errs = append(errs, ctx.Err())
			break
		}
		v := url.Values{"q": {q}, "hl": {"pt-BR"}, "gl": {"BR"}, "ceid": {"BR:pt-419"}}
		body, err := s.Client.Get(ctx, base+"?"+v.Encode())
		if err != nil {
			errs = append(errs, fmt.Errorf("news %q: %w", q, err))
			continue
		}
		var feed rssFeed
		if err := xml.Unmarshal(body, &feed); err != nil {
			errs = append(errs, fmt.Errorf("news %q: decode: %w", q, err))
			continue
		}
		for _, it := range feed.Items {
			r, ok := ParseHeadline(it.Title, s.funds())
			if !ok || !keepStage(r, stages) {
				continue
			}
			r.NewsURL = strings.TrimSpace(it.Link)
			if r.Outlet == "" {
				r.Outlet = strings.TrimSpace(it.Source)
			}
			if t, err := time.Parse(time.RFC1123, strings.TrimSpace(it.PubDate)); err == nil {
				r.RoundAt = t.UTC()
			} else if t, err := time.Parse(time.RFC1123Z, strings.TrimSpace(it.PubDate)); err == nil {
				r.RoundAt = t.UTC()
			}
			byID[r.ID] = merge(byID[r.ID], r)
		}
	}
	for _, r := range byID {
		found = append(found, r)
	}
	slices.SortFunc(found, func(a, b model.Startup) int {
		if c := b.RoundAt.Compare(a.RoundAt); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
	return found, errs
}

// keepStage keeps the wanted stages, and a round of unknown stage when the
// news names a tracked fund.
func keepStage(r model.Startup, stages []string) bool {
	if r.Stage == "" {
		return len(r.Investors) > 0
	}
	return slices.Contains(stages, r.Stage)
}

// merge keeps the most recent round of a company and every tracked fund
// named in any of its news.
func merge(old, r model.Startup) model.Startup {
	if old.ID == "" {
		return r
	}
	newer, other := r, old
	if old.RoundAt.After(r.RoundAt) {
		newer, other = old, r
	}
	if newer.Amount == "" && other.Amount != "" && newer.Stage == other.Stage {
		newer.Amount = other.Amount
	}
	if newer.Stage == "" {
		newer.Stage = other.Stage
	}
	newer.Brazil = newer.Brazil || other.Brazil
	for _, inv := range other.Investors {
		if !slices.Contains(newer.Investors, inv) {
			newer.Investors = append(newer.Investors, inv)
		}
	}
	return newer
}

var (
	reStage = []struct {
		re    *regexp.Regexp
		stage string
	}{
		{regexp.MustCompile(`(?i)\bpr[ée][- ]?seed\b`), StagePreSeed},
		{regexp.MustCompile(`(?i)\bs[ée]ries?\s+[b-h]\b`), stageLater},
		{regexp.MustCompile(`(?i)\bs[ée]ries?\s+a\b`), StageSeriesA},
		{regexp.MustCompile(`(?i)\b(seed|semente|anjo|angel)\b`), StageSeed},
	}
	reAmount = regexp.MustCompile(`(?i)(R\$|US\$|U\$|€|\$)\s?\d[\d.,]*\s?(mil(h(ão|ões|oes|ao))?|mi\b|bi(lh(ão|ões|oes|ao))?|M\b|k\b|million)?`)
	// reRoundWords: the headline is about money going into a company.
	reRoundWords = regexp.MustCompile(`(?i)\b(capta|captam|levanta|levantam|recebe|recebem|rodada|aporte|investe|investem|investimento|cheque|lidera|lideram|liderou|raises|funding)\b`)
	// reCompanyVerb: "<Company> capta ...", "<Company> levanta ...".
	reCompanyVerb = regexp.MustCompile(`^(.+?)\s+(?i:capta|captam|levanta|levantam|recebe|recebem|atrai|fecha|faz|completa|amplia|anuncia|conclui|garante|obtém|obtem|estende|raises|secures|closes|lands)\b`)
	// reInvestorVerb: "<Fund> investe na <Company>", "<Fund> lidera rodada ... na <Company>".
	reInvestorVerb = regexp.MustCompile(`(?i)\b(?:investe|investem|aporta|aportam|aposta|apostam|lidera|lideram|liderou|co-?lidera|entra|entram)\b.*?\s(?:na|no|da|do|em)\s+(.+)$`)
	reFundNews     = regexp.MustCompile(`(?i)\b(fundo|gestora|fund)\b`)
)

// descriptors are words that come before a company's name in headlines
// ("a healthtech mineira Matria") and are skipped.
var descriptors = map[string]bool{
	"a": true, "o": true, "as": true, "os": true, "startup": true, "startups": true, "scale-up": true,
	"empresa": true, "plataforma": true, "brasileira": true, "brasileiro": true, "nova": true, "novo": true,
	"mexicana": true, "argentina": true, "chilena": true, "colombiana": true, "uruguaia": true, "peruana": true,
	"paulista": true, "paulistana": true, "mineira": true, "carioca": true, "gaúcha": true, "gaucha": true,
	"catarinense": true, "paranaense": true, "pernambucana": true, "baiana": true, "cearense": true, "goiana": true,
	"capixaba": true, "potiguar": true, "amazonense": true, "nordestina": true, "latino-americana": true,
}

// isSectorWord matches "fintech", "healthtech", "edtech", "agtech" and the
// like, which headlines put before a company's name.
func isSectorWord(w string) bool {
	w = strings.ToLower(w)
	return strings.HasSuffix(w, "tech") || strings.HasSuffix(w, "techs") || w == "saas" || w == "unicórnio"
}

// connectors may sit between the capitalized words of a name.
var connectors = map[string]bool{"de": true, "do": true, "da": true, "dos": true, "das": true, "e": true, "&": true}

// ParseHeadline reads a Google News headline ("Title - Outlet") and returns
// the startup it is about, its stage and amount, and the tracked funds it
// names. ok is false when no company name can be read or the news is about
// a fund raising money rather than a startup.
func ParseHeadline(title string, funds []string) (r model.Startup, ok bool) {
	title = strings.TrimSpace(title)
	if i := strings.LastIndex(title, " - "); i > 0 {
		r.Outlet = strings.TrimSpace(title[i+3:])
		title = strings.TrimSpace(title[:i])
	}
	r.Headline = title
	r.Amount = strings.TrimSpace(reAmount.FindString(title))
	if r.Amount == "" && !reRoundWords.MatchString(title) {
		return r, false
	}
	for _, s := range reStage {
		if s.re.MatchString(title) {
			r.Stage = s.stage
			break
		}
	}
	if r.Stage == stageLater {
		return r, false
	}
	folded := collectors.FoldASCII(title)
	for _, f := range funds {
		if containsWord(folded, collectors.FoldASCII(f)) && !slices.Contains(r.Investors, f) {
			r.Investors = append(r.Investors, f)
		}
	}

	name := ""
	if m := reInvestorVerb.FindStringSubmatch(title); m != nil {
		name = companyName(m[1])
	}
	if name == "" {
		if m := reCompanyVerb.FindStringSubmatch(title); m != nil && !reFundNews.MatchString(title) {
			lead := m[1]
			if i := strings.LastIndex(lead, ","); i >= 0 { // "Com Kaszek, Omnichat faz..."
				lead = lead[i+1:]
			}
			name = companyName(lead)
		}
	}
	if name == "" {
		return r, false
	}
	id := ID(name)
	for _, f := range funds { // the news is about the fund itself
		if fid := ID(f); id == fid || strings.HasPrefix(id, fid) {
			return r, false
		}
	}
	r.Name, r.ID = name, id
	r.Brazil = strings.HasPrefix(r.Amount, "R$") || len(r.Investors) > 0
	return r, true
}

// companyName reads a company name at the start of s: descriptors are
// skipped, then up to four words that start with a capital letter or a
// digit, joined by connectors like "de". It returns "" when s does not start
// with such a name.
func companyName(s string) string {
	s = strings.TrimSpace(strings.Trim(s, `"'“”‘’`))
	if i := strings.IndexAny(s, ",:;(—–"); i >= 0 {
		s = s[:i]
	}
	words := strings.Fields(s)
	for len(words) > 0 && (descriptors[strings.ToLower(words[0])] || isSectorWord(words[0])) {
		words = words[1:]
	}
	var name []string
	for _, w := range words {
		w = strings.Trim(w, `"'“”‘’.`)
		if w == "" {
			break
		}
		if connectors[w] && len(name) > 0 {
			name = append(name, w)
			continue
		}
		first, _ := utf8.DecodeRuneInString(w)
		if !unicode.IsUpper(first) && !unicode.IsDigit(first) {
			break
		}
		name = append(name, w)
		if len(name) >= 4 {
			break
		}
	}
	for len(name) > 0 && connectors[name[len(name)-1]] {
		name = name[:len(name)-1]
	}
	if len(name) == 0 {
		return ""
	}
	out := strings.Join(name, " ")
	low := strings.ToLower(out)
	if strings.HasPrefix(low, "ex-") || low == "startup" || low == "rodadas" || low == "brasil" {
		return ""
	}
	if len(name) > 1 && out == strings.ToUpper(out) && len(out) > 8 { // "INTELIGÊNCIA ARTIFICIAL": a section label
		return ""
	}
	return out
}

// ID is the key of a startup: its name folded to lowercase ASCII letters
// and digits.
func ID(name string) string {
	var b strings.Builder
	for _, r := range collectors.FoldASCII(name) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// containsWord reports whether the folded text holds the folded word as a
// whole word (so "norte" does not match "nordeste").
func containsWord(text, word string) bool {
	word = strings.TrimSpace(word)
	if word == "" {
		return false
	}
	for i := 0; ; {
		j := strings.Index(text[i:], word)
		if j < 0 {
			return false
		}
		j += i
		end := j + len(word)
		before := j == 0 || !isWordByte(text[j-1])
		after := end == len(text) || !isWordByte(text[end])
		if before && after {
			return true
		}
		i = j + 1
	}
}

func isWordByte(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= '0' && b <= '9'
}
