package normalize

import (
	"regexp"
	"sort"
	"strings"
	"sync"

	"github.com/code-lucasgabriel/startups-cockpit/dictionaries"
)

// matcher finds canonical skills in text. Terms are matched longest first
// and each match masks its bytes, so "react native" is not also "react" and
// "google cloud" is never "go".
type matcher struct {
	terms []term
}

type term struct {
	text      string   // lowercase
	canonical string   // canonical skill
	exact     []string // when set, the original text must equal one of these
}

var (
	matcherMu    sync.Mutex
	matcherCache = map[*dictionaries.Dicts]*matcher{}
)

// matcherFor builds (once per Dicts) the matcher for d.
func matcherFor(d *dictionaries.Dicts) *matcher {
	matcherMu.Lock()
	defer matcherMu.Unlock()
	if m, ok := matcherCache[d]; ok {
		return m
	}
	exact := map[string][]string{}
	for _, e := range d.ExactCase {
		k := strings.ToLower(e)
		exact[k] = append(exact[k], e)
	}
	m := &matcher{}
	for canon, syns := range d.Skills {
		for _, s := range append([]string{canon}, syns...) {
			m.terms = append(m.terms, term{text: s, canonical: canon, exact: exact[s]})
		}
	}
	sort.Slice(m.terms, func(i, j int) bool {
		a, b := m.terms[i], m.terms[j]
		if len(a.text) != len(b.text) {
			return len(a.text) > len(b.text)
		}
		return a.text < b.text
	})
	matcherCache[d] = m
	return m
}

// find returns the canonical skills in text, in no particular order.
func (m *matcher) find(text string) map[string]bool {
	found := map[string]bool{}
	if text == "" {
		return found
	}
	lower := asciiLower(text)
	masked := make([]bool, len(text))
	for _, t := range m.terms {
		for from := 0; from < len(lower); {
			i := strings.Index(lower[from:], t.text)
			if i < 0 {
				break
			}
			i += from
			j := i + len(t.text)
			from = i + 1
			if !boundaryBefore(lower, i) || !boundaryAfter(lower, j) || anyMasked(masked, i, j) {
				continue
			}
			orig := text[i:j]
			if t.exact != nil && !contains(t.exact, orig) {
				continue
			}
			if t.canonical == "go" && t.text == "go" && !isGoLanguage(text, i, j) {
				continue
			}
			found[t.canonical] = true
			for k := i; k < j; k++ {
				masked[k] = true
			}
		}
	}
	return found
}

// asciiLower lowercases ASCII letters only, so byte offsets match the input.
func asciiLower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 'a' - 'A'
		}
	}
	return string(b)
}

func isAlnum(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c >= 0x80
}

func boundaryBefore(s string, i int) bool {
	if i == 0 {
		return true
	}
	c := s[i-1]
	// "@go", "#go" and ".net"-style prefixes are not word starts.
	return !isAlnum(c) && c != '@' && c != '#'
}

func boundaryAfter(s string, j int) bool {
	if j >= len(s) {
		return true
	}
	c := s[j]
	if isAlnum(c) || c == '+' || c == '#' {
		return false
	}
	// "node.js" after "node": a dot followed by a letter continues the word.
	if c == '.' && j+1 < len(s) && isAlnum(s[j+1]) {
		return false
	}
	return true
}

func anyMasked(masked []bool, i, j int) bool {
	for k := i; k < j; k++ {
		if masked[k] {
			return true
		}
	}
	return false
}

func contains(ss []string, s string) bool {
	for _, x := range ss {
		if x == s {
			return true
		}
	}
	return false
}

var (
	// Words after "go" that make it the English verb or idiom.
	reGoVerbAfter = regexp.MustCompile(`(?i)^(?:-to\b|[- ]to[- ]market\b|\s+above\b|\s+beyond\b|\s+the extra mile\b|[- ]live\b|[- ]getters?\b|\s+get\b|\s+ahead\b|\s+far\b|\s+deep\b|\s+through\b|\s+out\b|\s+back\b|\s+for it\b|\s+hand in hand\b|\s+big\b|\s+fast\b|\s+wrong\b|\s+there\b|\s+a long way\b|\s*!)`)
	// Words before "go" that make it the verb ("let's go", "on the go").
	reGoVerbBefore = regexp.MustCompile(`(?i)(?:\blet'?s|\blet us|\bon the|\bready to|\bgood to|\bway to|\bwill|\bcan|\bto|\bwe|\byou|\bthey|\bmust|\bshould|\bwould|\bcould|\b(?:don't|didn't|never))\s+$`)
	// After a sentence-initial "Go", the next token must look technical.
	reGoStartOK = regexp.MustCompile(`(?i)^(?:\s*$|-(?:based|powered|native|first|centric)\b|\s*[,;:/)(&]|\s+(?:and|or|is|was|lang|language|developer|engineer|engineering|services?|microservices|backend|programming|code|codebase|experience|expertise|skills|knowledge|proficiency|modules|generics|in\s+prod(?:uction)?|at\s+scale|\d)\b)`)
	// "to Go" is the language when a migration or skill verb precedes it.
	reGoToLang = regexp.MustCompile(`(?i)\b(?:from \w+(?:\s\w+)?|migrat\w*|port\w*|rewrit\w*|moved?|switch\w*|transition\w*|contribut\w*|translat\w*)\s+to\s+$`)
)

// isGoLanguage applies the context rule for a bare "go" at text[i:j]:
//
//   - "Go" mid-sentence is the language unless it is an idiom: "go-to",
//     "Go to market", "on the Go", "let's Go".
//   - "Go" at the start of a sentence or bullet is the language only when
//     followed by something technical: "Go, Rust", "Go is our language".
//   - lowercase "go" or "GO" count only in a list: "go/rust", "python, go,".
func isGoLanguage(text string, i, j int) bool {
	before, after := text[:i], text[j:]
	if reGoVerbAfter.MatchString(after) {
		return false
	}
	if reGoVerbBefore.MatchString(before) && !reGoToLang.MatchString(before) {
		return false
	}
	word := text[i:j]
	if word != "Go" {
		return inList(before, after)
	}
	if sentenceStart(before) {
		return reGoStartOK.MatchString(after) || inList(before, after)
	}
	return true
}

// sentenceStart reports whether a word after before starts a sentence,
// line or bullet.
func sentenceStart(before string) bool {
	t := strings.TrimRight(before, " \t")
	if t == "" {
		return true
	}
	switch t[len(t)-1] {
	case '\n', '.', '!', '?', '-', '*', ':', '(':
		return true
	}
	return strings.HasSuffix(t, "•")
}

// inList reports whether a word sits inside a list of technologies: right
// next to "/" or "|", or between list separators (",", ";", ":", "(", ")").
func inList(before, after string) bool {
	b := strings.TrimRight(before, " ")
	a := strings.TrimLeft(after, " ")
	prev, next := byte(0), byte(0)
	if b != "" {
		prev = b[len(b)-1]
	}
	if a != "" {
		next = a[0]
	}
	if prev == '/' || next == '/' || prev == '|' || next == '|' {
		return true
	}
	sep := func(c byte) bool { return c == ',' || c == ';' || c == '(' || c == ')' || c == ':' }
	return sep(prev) && (sep(next) || next == 0 || next == '\n' || strings.HasPrefix(a, "and ") || strings.HasPrefix(a, "or ")) ||
		sep(next) && (strings.HasSuffix(b, " and") || strings.HasSuffix(b, " or"))
}

var (
	// Section headings. A heading is a short line (optionally "## ",
	// "**...**" or ending in ":") whose text starts with one of these.
	reNiceHeading  = regexp.MustCompile(`(?i)^(nice[- ]to[- ]haves?|bonus( points)?|pluses|plus|preferred( qualifications| skills| experience)?|it'?s a plus|would be (great|nice)|good to have|desirable|desired|extra credit|diferenciais|diferencial|desej[áa]vel|ser[áa] um diferencial)\b`)
	reReqHeading   = regexp.MustCompile(`(?i)^(requirements?|qualifications|minimum qualifications|basic qualifications|required( skills| qualifications| experience)?|must[- ]haves?|what you'?ll need|what you need|what we'?re looking for|what we look for|who you are|about you|you have|you should have|you'?ll have|skills|tech stack|our stack|stack|requisitos|o que esperamos|o que buscamos|qualifica[çc][õo]es)\b`)
	reOtherHeading = regexp.MustCompile(`(?i)^(responsibilities|what you'?ll do|what you will do|the role|about the role|about us|about the company|who we are|benefits|perks|compensation|salary|how to apply|our values|why join|why us|interview process|hiring process|location|atividades|responsabilidades|benef[íi]cios|sobre (n[óo]s|a empresa|a vaga))\b`)
	// Inline nice-to-have marker inside a requirement line.
	reNiceInline  = regexp.MustCompile(`(?i)(\bis a (big )?plus\b|\bare a plus\b|\ba plus\b|\(plus\)|\bnice[- ]to[- ]have\b|\bbonus\b|\bpreferred\b|\bdesirable\b|\bdiferencial\b|\bdesej[áa]vel\b|\bideally\b)`)
	reSentenceEnd = regexp.MustCompile(`[.;!?](?:\s+|$)`)
	reBullet      = regexp.MustCompile(`^\s*([-*•·]|\d+[.)])\s+`)
)

type section int

const (
	sectionNone section = iota
	sectionRequired
	sectionNice
	sectionOther
)

// classifyHeading returns the section a line opens. A heading is a line
// "Heading: rest" whose head is short, or a short line with no comma or
// period ("Nice to have", "## Requirements").
func classifyHeading(line string) (section, bool) {
	t := strings.TrimSpace(line)
	t = strings.TrimLeft(t, "#*_ ")
	t = strings.TrimRight(t, "*_ ")
	head := t
	if k := strings.IndexByte(t, ':'); k >= 0 {
		head = strings.TrimRight(t[:k], "*_ ")
	} else if len(t) > 50 || strings.ContainsAny(t, ",.") {
		return sectionNone, false
	}
	if head == "" || len(head) > 50 {
		return sectionNone, false
	}
	switch {
	case reNiceHeading.MatchString(head):
		return sectionNice, true
	case reReqHeading.MatchString(head):
		return sectionRequired, true
	case reOtherHeading.MatchString(head):
		return sectionOther, true
	}
	return sectionNone, false
}

// ExtractSkills finds canonical skills in text and splits them into required
// and nice-to-have (plan 11.4). Skills under a nice-to-have heading ("Nice to
// have", "Bonus", "Plus") or on a line marked as a plus ("Kafka is a plus",
// "- Bonus: Rust") are nice; everything else is required, so text with no
// sections is all required. A skill found in both lists is kept only in
// required. Both lists are sorted and deduplicated. A nil d uses the
// embedded dictionaries.
func ExtractSkills(text string, d *dictionaries.Dicts) (required, nice []string) {
	if d == nil {
		d = defaults()
	}
	m := matcherFor(d)
	req, nic := map[string]bool{}, map[string]bool{}
	cur := sectionNone
	for _, line := range strings.Split(text, "\n") {
		lineNice := false
		if bullet := reBullet.FindString(line); bullet != "" {
			// A bullet never opens a section, but "- Plus: Rust" marks itself.
			if s, ok := classifyHeading(line[len(bullet):]); ok && s == sectionNice {
				lineNice = true
			}
		} else if s, ok := classifyHeading(line); ok {
			cur = s
		}
		lineNice = lineNice || cur == sectionNice
		// Inline markers apply per sentence: in "Go, Kafka. Nice to have:
		// Rust" only Rust is nice.
		for _, sent := range splitSentences(line) {
			dst := req
			if lineNice || reNiceInline.MatchString(sent) {
				dst = nic
			}
			for k := range m.find(sent) {
				dst[k] = true
			}
		}
	}
	for k := range req {
		required = append(required, k)
	}
	for k := range nic {
		if !req[k] {
			nice = append(nice, k)
		}
	}
	sort.Strings(required)
	sort.Strings(nice)
	return required, nice
}

// splitSentences splits a line at ".", ";", "!" or "?" followed by a space,
// so "Node.js" stays whole.
func splitSentences(line string) []string {
	var out []string
	start := 0
	for _, m := range reSentenceEnd.FindAllStringIndex(line, -1) {
		out = append(out, line[start:m[0]+1])
		start = m[1]
	}
	if start < len(line) {
		out = append(out, line[start:])
	}
	return out
}
