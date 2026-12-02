package collectors

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/code-lucasgabriel/startups-cockpit/dictionaries"
	"github.com/code-lucasgabriel/startups-cockpit/model"
	"github.com/code-lucasgabriel/startups-cockpit/normalize"
	"github.com/code-lucasgabriel/startups-cockpit/profile"
)

// HN collects the top-level comments of the latest "Ask HN: Who is hiring?"
// thread through the Algolia HN API.
//
// Comments whose first line is not a "Company | Role | Location | ..."
// header are skipped; their count and ids are kept in Unparsed and
// UnparsedIDs after Fetch so the optional AI layer can read them later.
type HN struct {
	Client  *Client
	BaseURL string // default https://hn.algolia.com
	StoryID string // optional: fetch this thread instead of the latest

	// Filled by Fetch.
	Unparsed    int
	UnparsedIDs []string
}

// NewHN builds the HN collector. Params: story_id.
func NewHN(src profile.Source, c *Client) (Collector, error) {
	if c == nil {
		return nil, errors.New("hn: nil client")
	}
	return &HN{Client: c, BaseURL: boardBase(src, "https://hn.algolia.com"), StoryID: src.Params["story_id"]}, nil
}

// Name implements Collector.
func (h *HN) Name() string { return "hn" }

type hnSearch struct {
	Hits []struct {
		ObjectID   string `json:"objectID"`
		Title      string `json:"title"`
		CreatedAtI int64  `json:"created_at_i"`
	} `json:"hits"`
}

type hnItem struct {
	ID         int64    `json:"id"`
	CreatedAtI int64    `json:"created_at_i"`
	Author     *string  `json:"author"`
	Title      string   `json:"title"`
	Text       *string  `json:"text"`
	Children   []hnItem `json:"children"`
}

const hnThreadPrefix = "ask hn: who is hiring?"

// latestStory returns the id of the newest "Who is hiring?" story.
func (h *HN) latestStory(ctx context.Context) (string, error) {
	u := strings.TrimRight(h.BaseURL, "/") + "/api/v1/search_by_date?tags=story,author_whoishiring"
	body, err := h.Client.Get(ctx, u)
	if err != nil {
		return "", err
	}
	var s hnSearch
	if err := json.Unmarshal(body, &s); err != nil {
		return "", fmt.Errorf("decode search: %w", err)
	}
	best, bestAt := "", int64(-1)
	for _, hit := range s.Hits {
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(hit.Title)), hnThreadPrefix) && hit.CreatedAtI > bestAt {
			best, bestAt = hit.ObjectID, hit.CreatedAtI
		}
	}
	if best == "" {
		return "", errors.New(`no "Ask HN: Who is hiring?" story found`)
	}
	return best, nil
}

// Fetch implements Collector.
func (h *HN) Fetch(ctx context.Context) ([]model.RawJob, error) {
	h.Unparsed, h.UnparsedIDs = 0, nil
	id := h.StoryID
	if id == "" {
		var err error
		if id, err = h.latestStory(ctx); err != nil {
			return nil, fmt.Errorf("hn: %w", err)
		}
	}
	body, err := h.Client.Get(ctx, strings.TrimRight(h.BaseURL, "/")+"/api/v1/items/"+id)
	if err != nil {
		return nil, fmt.Errorf("hn: %w", err)
	}
	var story hnItem
	if err := json.Unmarshal(body, &story); err != nil {
		return nil, fmt.Errorf("hn: decode item: %w", err)
	}
	var out []model.RawJob
	for _, c := range story.Children {
		if c.Author == nil || c.Text == nil || strings.TrimSpace(*c.Text) == "" {
			continue // deleted or empty
		}
		cid := strconv.FormatInt(c.ID, 10)
		text := hnText(*c.Text)
		company, role, loc, remote, ok := ParseHNHeader(text)
		if !ok {
			h.Unparsed++
			h.UnparsedIDs = append(h.UnparsedIDs, cid)
			continue
		}
		header, _, _ := strings.Cut(text, "\n")
		j := model.RawJob{
			Source:      "hn",
			ExternalID:  cid,
			Company:     company,
			CompanySlug: boardSlug(company),
			Title:       role,
			URL:         "https://news.ycombinator.com/item?id=" + cid,
			Location:    loc,
			Remote:      remote,
			Description: text,
			SalaryText:  hnSalary(header),
			Extra: map[string]string{
				"story_id": id,
				"author":   *c.Author,
				"header":   strings.TrimSpace(header),
			},
		}
		if c.CreatedAtI > 0 {
			j.PostedAt = time.Unix(c.CreatedAtI, 0).UTC()
		}
		out = append(out, j)
	}
	return out, nil
}

// hnText turns an HN comment's HTML into plain text. HN separates
// paragraphs with a bare <p>, which StripHTML does not treat as a break.
func hnText(s string) string {
	s = reHNParagraph.ReplaceAllString(s, "\n<p>")
	return StripHTML(s)
}

var (
	reHNParagraph = regexp.MustCompile(`(?i)<p\s*>`)
	reHNRemote    = regexp.MustCompile(`(?i)\bremote\b`)
	reHNNoRemote  = regexp.MustCompile(`(?i)\b(no|not|non)[\s-]+remote\b`)
	reHNOnsite    = regexp.MustCompile(`(?i)\b(on[\s-]?site|onsite|in[\s-]office|hybrid)\b`)
	reHNSalary    = regexp.MustCompile(`(?i)([$€£₹¥]\s?\d|R\$\s?\d|\d\s?k\b|\b(usd|eur|gbp|brl|cad|inr|jpy)\b|\b(lpa|ctc)\b|\bsalary\b|\bcompensation\b|/\s?(yr|year|hr|hour)\b|\bper (year|hour|month)\b)`)
	reHNURL       = regexp.MustCompile(`(?i)^(https?://|www\.)\S+$|^\S+\.(com|io|ai|co|dev|org|net|app|xyz|so|tech)(/\S*)?$`)
	reHNJobType   = regexp.MustCompile(`(?i)^(full[\s-]?time|part[\s-]?time|contract(or)?|freelance|intern(ship)?s?|ft|pt|permanent|temporary|full[\s-]?time,? .*|(full|part)[\s-]?time\s*(/|&|and|,)\s*.*)$`)
	reHNVisa      = regexp.MustCompile(`(?i)\bvisa\b`)
	reHNYC        = regexp.MustCompile(`(?i)\s*[(\[]\s*(yc|y combinator)\b[^)\]]*[)\]]`)
)

// hnTrim trims spaces, emojis and punctuation at both ends but keeps
// closing brackets (e.g. "REMOTE (US only)").
func hnTrim(s string) string {
	s = strings.TrimFunc(s, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != ')' && r != ']' && r != '$' && r != '€' && r != '£' && r != '₹' && r != '¥'
	})
	// Drop emojis and other symbols inside, then collapse spaces.
	s = strings.Map(func(r rune) rune {
		if unicode.Is(unicode.So, r) || unicode.Is(unicode.Sk, r) || r == '️' || r == '‍' {
			return -1
		}
		return r
	}, s)
	return strings.Join(strings.Fields(s), " ")
}

// hnSegment is what one pipe-separated piece of a header holds.
type hnSegment int

const (
	hnSkip    hnSegment = iota // empty, salary, URL, job type, visa
	hnWorkset                  // remote / onsite / hybrid flag, maybe with a place
	hnRole                     // a job title or a list of roles
	hnPlace                    // a city, country or region
	hnOther                    // anything else: a tagline, a stack, a city we do not know
)

// reHNRoleWord catches titles that normalize.IsEngineeringRole leaves out
// on purpose (manager, designer, intern...) and the "Multiple roles" style.
var reHNRoleWord = regexp.MustCompile(`(?i)\b(engineer(s|ing)?|developers?|devs?|programmers?|designers?|managers?|director|head of|leads?|scientists?|researchers?|research|analysts?|architects?|interns?|internships?|cto|ceo|cfo|coo|vp|founders?|co-?founders?|founding|roles?|positions?|openings?|sre|swe|sde|devops|specialists?|consultants?|administrators?|sysadmins?|technicians?|recruiters?|marketers?|writers?|staff|principal|hackers?|generalists?|account executives?|ml|ai|frontend|backend|full[- ]?stack|mobile|qa|ops)\b`)

// reHNCityState matches "Berkeley, CA" and "Dayton, OH": a capitalised place
// followed by a two-letter state or province code.
var reHNCityState = regexp.MustCompile(`\b[A-Z][a-zA-Z.'-]+(?:\s[A-Z][a-zA-Z.'-]+)*,\s*[A-Z]{2}\b`)

// reHNURLIn finds a URL inside a segment ("Apply: https://...").
var reHNURLIn = regexp.MustCompile(`(?i)https?://\S+`)

// hnPlaces is the place half of the location dictionary: every pattern that
// names a country, region or city, whether or not Brazil can apply.
var hnPlaces = sync.OnceValue(func() []*regexp.Regexp {
	l := dictionaries.MustLoad().Locations
	var out []*regexp.Regexp
	for _, re := range []*regexp.Regexp{l.Yes, l.YesLocation, l.No, l.NoLocation} {
		if re != nil {
			out = append(out, re)
		}
	}
	return out
})

func hnIsPlace(seg string) bool {
	if reHNCityState.MatchString(seg) {
		return true
	}
	for _, re := range hnPlaces() {
		if re.MatchString(seg) {
			return true
		}
	}
	return false
}

// hnIsLink reports a bare URL or a URL with a short label ("Apply: <url>").
func hnIsLink(seg string) bool {
	if reHNURL.MatchString(seg) {
		return true
	}
	return reHNURLIn.MatchString(seg) && len(strings.Fields(reHNURLIn.ReplaceAllString(seg, ""))) <= 2
}

// hnClassify says what one header segment holds. The checks run from the
// most to the least certain: a remote/onsite word wins over everything, so
// "Remote (US)" is a location and never a title.
func hnClassify(seg string) hnSegment {
	switch {
	case seg == "":
		return hnSkip
	case reHNRemote.MatchString(seg) || reHNOnsite.MatchString(seg):
		return hnWorkset
	case reHNSalary.MatchString(seg), hnIsLink(seg), reHNJobType.MatchString(seg), reHNVisa.MatchString(seg):
		return hnSkip
	case normalize.IsEngineeringRole(seg) || reHNRoleWord.MatchString(seg):
		return hnRole
	case hnIsPlace(seg):
		return hnPlace
	}
	return hnOther
}

// ParseHNHeader parses the first line of a "Who is hiring?" comment, a
// "Company | Role | Location | REMOTE | $salary | url" header whose order
// after the company varies from post to post. Each segment is classified by
// what it holds, not by where it is:
//
//   - remote/onsite/hybrid segments and places (from the locations
//     dictionary, or "City, ST") form the location, in header order;
//   - the first role-like segment is the role;
//   - salary, URL, job-type and visa segments are ignored;
//   - an unclassified segment fills the role when no role was found, and
//     the next one is taken as an unknown city when no place was named.
//
// A "(YC W21)" suffix is removed from the company. ok is false when the
// line has no "|" or the company is empty.
func ParseHNHeader(text string) (company, role, location string, remote bool, ok bool) {
	line, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	if !strings.Contains(line, "|") {
		return "", "", "", false, false
	}
	parts := strings.Split(line, "|")
	company = hnTrim(reHNYC.ReplaceAllString(parts[0], ""))
	if company == "" || len(company) > 100 {
		return "", "", "", false, false
	}
	type item struct {
		seg  string
		kind hnSegment
	}
	var items []item
	hasPlace := false
	for _, p := range parts[1:] {
		seg := hnTrim(p)
		kind := hnClassify(seg)
		if kind == hnSkip {
			continue
		}
		if kind == hnRole && role == "" {
			role = seg
		}
		if kind == hnPlace || kind == hnWorkset && hnIsPlace(seg) {
			hasPlace = true
		}
		items = append(items, item{seg, kind})
	}
	var locs []string
	roleFromOther := role == ""
	for _, it := range items {
		switch it.kind {
		case hnPlace, hnWorkset:
			locs = append(locs, it.seg)
		case hnOther:
			switch {
			case roleFromOther:
				role, roleFromOther = it.seg, false
			case !hasPlace:
				locs = append(locs, it.seg) // a city the dictionary does not know
				hasPlace = true
			}
		}
	}
	location = strings.Join(locs, " | ")
	for _, l := range locs {
		if reHNRemote.MatchString(l) && !reHNNoRemote.MatchString(l) {
			remote = true
		}
	}
	return company, role, location, remote, true
}

// hnSalary returns the header segments that look like compensation,
// joined by " | ".
func hnSalary(header string) string {
	var out []string
	for i, p := range strings.Split(header, "|") {
		seg := hnTrim(p)
		if i == 0 || seg == "" || reHNURL.MatchString(seg) {
			continue
		}
		if reHNSalary.MatchString(seg) {
			out = append(out, seg)
		}
	}
	return strings.Join(out, " | ")
}
