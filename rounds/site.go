package rounds

import (
	"context"
	"errors"
	"html"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/code-lucasgabriel/startups-cockpit/collectors"
	"github.com/code-lucasgabriel/startups-cockpit/model"
)

// ErrNoSite means no guessed domain served a page that names the company.
var ErrNoSite = errors.New("site da empresa não encontrado")

// tlds are tried in order when guessing a startup's domain.
var tlds = []string{".com.br", ".com", ".ai", ".io", ".app", ".co", ".tech"}

var (
	reTitle    = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)
	reMetaName = regexp.MustCompile(`(?is)<meta[^>]+(?:property|name)=["'](?:og:site_name|og:title|application-name)["'][^>]*content=["']([^"']*)["']`)
	reParked   = regexp.MustCompile(`(?i)(for sale|à venda|a venda|buy this domain|domain (is )?parked|parked domain|godaddy|hostgator|registro\.br|sedo|dan\.com|hugedomains|domínio|dominio|coming soon|em construção|index of /)`)
)

var rePortuguese = regexp.MustCompile(`(?i)(<html[^>]+lang=["']?pt|og:locale["'][^>]*content=["']pt|content=["']pt_BR)`)

// ResolveDomain guesses the startup's site from its name (vereda.com.br,
// vereda.com, ...) and returns the first that answers with a page whose
// title or site name holds the company name. brazilian is true for a .br
// domain or a page in Portuguese: a generic name (Bull, Maple) can land on
// an unrelated foreign company, so a guess that is neither stays
// unconfirmed. c should not retry: most guesses do not exist.
func ResolveDomain(ctx context.Context, c *collectors.Client, name string) (host string, brazilian bool, err error) {
	for _, host := range domainGuesses(name) {
		if ctx.Err() != nil {
			return "", false, ctx.Err()
		}
		body, err := c.Get(ctx, "https://"+host+"/")
		if err != nil {
			continue
		}
		if namesCompany(body, name) {
			return host, strings.HasSuffix(host, ".br") || rePortuguese.Match(body), nil
		}
	}
	return "", false, ErrNoSite
}

// domainGuesses lists the hosts tried for a name: the glued name, then the
// hyphenated one, with each TLD.
func domainGuesses(name string) []string {
	var words []string
	for w := range strings.FieldsSeq(collectors.FoldASCII(name)) {
		if w = strings.Trim(ID(w), "-"); w != "" {
			words = append(words, w)
		}
	}
	if len(words) == 0 {
		return nil
	}
	labels := []string{strings.Join(words, "")}
	if len(words) > 1 {
		labels = append(labels, strings.Join(words, "-"))
	}
	var out []string
	for _, l := range labels {
		for _, t := range tlds {
			out = append(out, l+t)
		}
	}
	return out
}

// namesCompany reports whether a page's title or site name holds the
// company name, and the page is not a parked or for-sale domain.
func namesCompany(page []byte, name string) bool {
	var heads []string
	if m := reTitle.FindSubmatch(page); m != nil {
		heads = append(heads, string(m[1]))
	}
	for _, m := range reMetaName.FindAllSubmatch(page, -1) {
		heads = append(heads, string(m[1]))
	}
	text := html.UnescapeString(strings.Join(heads, " | "))
	if text == "" || reParked.MatchString(text) {
		return false
	}
	folded := collectors.FoldASCII(text)
	want := strings.Join(strings.Fields(collectors.FoldASCII(name)), " ")
	return containsWord(folded, want) || containsWord(strings.ReplaceAll(folded, " ", ""), ID(name))
}

// Found is what a startup's own site publishes.
type Found struct {
	Emails     []model.Contact
	CareersURL string
	LinkedIn   string
	ATS        string // greenhouse | lever | ashby | gupy
	ATSSlug    string
}

var (
	reHref  = regexp.MustCompile(`(?i)href\s*=\s*["']([^"'#]+)["']`)
	reEmail = regexp.MustCompile(`[A-Za-z0-9._%+-]+@[A-Za-z0-9-]+(?:\.[A-Za-z0-9-]+)*\.[A-Za-z]{2,}`)
	// rePagePath: pages likely to list contacts or jobs.
	rePagePath = regexp.MustCompile(`(?i)(carreira|careers?|vagas|jobs|trabalhe|join|contato|contact|fale-conosco|sobre|about|quem-somos|time\b|team|equipe)`)
	reCareers  = regexp.MustCompile(`(?i)(carreira|careers?|vagas|jobs|trabalhe|join)`)
	reATSLink  = []struct {
		ats string
		re  *regexp.Regexp
	}{
		{"greenhouse", regexp.MustCompile(`(?i)^https?://(?:boards|job-boards)(?:\.eu)?\.greenhouse\.io/(?:embed/job_board\?for=)?([a-z0-9_-]+)`)},
		{"lever", regexp.MustCompile(`(?i)^https?://jobs\.(?:eu\.)?lever\.co/([a-z0-9._-]+)`)},
		{"ashby", regexp.MustCompile(`(?i)^https?://jobs\.ashbyhq\.com/([a-z0-9._%-]+)`)},
		{"gupy", regexp.MustCompile(`(?i)^https?://([a-z0-9-]+)\.gupy\.io`)},
	}
	reLinkedIn = regexp.MustCompile(`(?i)^https?://([a-z]+\.)?linkedin\.com/company/[^/?"']+`)
	reFileExt  = regexp.MustCompile(`(?i)\.(png|jpe?g|gif|svg|webp|css|js)$`)
)

// fallbackPaths are tried when the home page links to no contact or
// careers page.
var fallbackPaths = []string{"/contato", "/contact", "/carreiras", "/careers", "/trabalhe-conosco", "/vagas"}

// maxPages caps the pages read per site.
const maxPages = 7

// FindContacts reads the startup's home page and the pages it links to
// that look like contact, about, team or careers pages, and returns the
// email addresses on the company's own domain, its careers page, LinkedIn
// page and job board, if any.
func FindContacts(ctx context.Context, c *collectors.Client, domain string) (Found, error) {
	var f Found
	domain = strings.ToLower(strings.TrimSpace(domain))
	if domain == "" {
		return f, errors.New("sem domínio")
	}
	home := "https://" + domain + "/"
	body, err := c.Get(ctx, home)
	if err != nil {
		return f, err
	}
	pages := []string{home}
	read := map[string]bool{home: true}
	seen := map[string]bool{}
	scan := func(page string, body []byte) {
		for _, ct := range pageEmails(body, domain, page) {
			if !seen[ct.Email] {
				seen[ct.Email] = true
				f.Emails = append(f.Emails, ct)
			}
		}
	}
	scan(home, body)
	next := f.links(body, home, domain)
	if len(next) == 0 {
		for _, p := range fallbackPaths {
			next = append(next, "https://"+domain+p)
		}
	}
	for _, u := range next {
		if len(pages) >= maxPages || ctx.Err() != nil {
			break
		}
		if read[u] {
			continue
		}
		read[u] = true
		b, err := c.Get(ctx, u)
		if err != nil {
			continue
		}
		pages = append(pages, u)
		if f.CareersURL == "" && reCareers.MatchString(u) {
			f.CareersURL = u
		}
		scan(u, b)
		f.links(b, u, domain) // only for job boards and LinkedIn
	}
	slices.SortStableFunc(f.Emails, func(a, b model.Contact) int { return kindRank(a.Kind) - kindRank(b.Kind) })
	return f, ctx.Err()
}

// links returns the same-site pages worth reading from a page, and records
// job boards and the LinkedIn page it links to.
func (f *Found) links(body []byte, page, domain string) []string {
	base, err := url.Parse(page)
	if err != nil {
		return nil
	}
	var out []string
	for _, m := range reHref.FindAllSubmatch(body, -1) {
		ref := html.UnescapeString(strings.TrimSpace(string(m[1])))
		u, err := base.Parse(ref)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
			continue
		}
		abs := u.String()
		if f.LinkedIn == "" {
			if l := reLinkedIn.FindString(abs); l != "" {
				f.LinkedIn = l
			}
		}
		if f.ATS == "" {
			for _, a := range reATSLink {
				if s := a.re.FindStringSubmatch(abs); s != nil {
					f.ATS, f.ATSSlug = a.ats, strings.ToLower(s[1])
					if f.CareersURL == "" {
						f.CareersURL = abs
					}
					break
				}
			}
		}
		host := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
		if host != domain && !strings.HasSuffix(host, "."+domain) {
			continue
		}
		if reFileExt.MatchString(u.Path) || !rePagePath.MatchString(u.Path) {
			continue
		}
		u.Fragment, u.RawQuery = "", ""
		if s := u.String(); !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	// Careers pages first: they hold the hiring contacts.
	slices.SortStableFunc(out, func(a, b string) int {
		return boolRank(!reCareers.MatchString(a)) - boolRank(!reCareers.MatchString(b))
	})
	return out
}

func boolRank(b bool) int {
	if b {
		return 1
	}
	return 0
}

// skipLocal are mailbox names that are no use for outreach.
var skipLocal = regexp.MustCompile(`(?i)^(no-?reply|nao-?responda|privacy|privacidade|dpo|lgpd|encarregado|abuse|postmaster|webmaster|example|seu-?email|your-?email|email|nome|name|user|usuario)$`)

var (
	reHiringLocal  = regexp.MustCompile(`(?i)(jobs?|vagas?|carreiras?|careers?|^rh$|^hr$|talent|talentos|people|pessoas|recrut|recruit|hiring|trabalhe|join|selecao)`)
	reGeneralLocal = regexp.MustCompile(`(?i)^(contato|contact|contacto|hello|hi|hey|oi|ola|info|informacoes|comercial|sales|vendas|suporte|support|ajuda|help|atendimento|sac|parcerias?|partners?|imprensa|press|marketing|financeiro|finance|ouvidoria|team|time|admin|investidores|ir|legal|juridico|faleconosco|fale|geral|office|escritorio|billing|cobranca)$`)
	rePersonLocal  = regexp.MustCompile(`^[a-z]{2,}([._-][a-z]{2,}){0,2}$`)
)

// pageEmails returns the addresses on a page that belong to the company's
// domain, classified.
func pageEmails(body []byte, domain, page string) []model.Contact {
	text := html.UnescapeString(string(body))
	text = strings.NewReplacer(`\u003e`, ">", `\u003c`, "<", `\u0040`, "@", `\u0026`, "&", "u003e", " ", "u003c", " ",
		"%40", "@", "[at]", "@", "(at)", "@").Replace(text)
	var out []model.Contact
	for _, e := range reEmail.FindAllString(text, -1) {
		e = strings.ToLower(strings.Trim(e, "."))
		local, host, _ := strings.Cut(e, "@")
		if reFileExt.MatchString(e) || skipLocal.MatchString(local) {
			continue
		}
		if host != domain && !strings.HasSuffix(host, "."+domain) && !sameOrg(host, domain) {
			continue
		}
		out = append(out, model.Contact{Email: e, Kind: classify(local), Page: page})
	}
	return out
}

// sameOrg accepts mail on a sibling domain of the site (vereda.com for
// vereda.com.br).
func sameOrg(host, domain string) bool {
	label := func(h string) string {
		h, _, _ = strings.Cut(h, ".")
		return h
	}
	return label(host) == label(domain) && len(label(domain)) >= 3
}

func classify(local string) string {
	switch {
	case reHiringLocal.MatchString(local):
		return model.ContactHiring
	case reGeneralLocal.MatchString(local):
		return model.ContactGeneral
	case rePersonLocal.MatchString(local):
		return model.ContactPerson
	}
	return model.ContactGeneral
}

func kindRank(k string) int {
	switch k {
	case model.ContactHiring:
		return 0
	case model.ContactPerson:
		return 1
	}
	return 2
}

// LinkedInSearch returns a LinkedIn people search for the startup's founders
// and recruiters, to find the person to write to when the site lists no one.
func LinkedInSearch(name, role string) string {
	return "https://www.linkedin.com/search/results/people/?keywords=" + url.QueryEscape(role+" "+name)
}
