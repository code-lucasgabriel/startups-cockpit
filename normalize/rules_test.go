package normalize

import (
	"reflect"
	"strings"
	"testing"

	"github.com/code-lucasgabriel/startups-cockpit/model"
	"github.com/code-lucasgabriel/startups-cockpit/profile"
)

func TestEligibility(t *testing.T) {
	cases := []struct {
		name     string
		location string
		desc     string
		remote   bool
		want     model.Eligibility
		evidence string // substring expected in the evidence
	}{
		{name: "americas in location", location: "Remote (Americas)", remote: true, want: model.EligibleYes, evidence: "Location: Remote (Americas)"},
		{name: "latam", location: "Remote - LATAM", want: model.EligibleYes, evidence: "Location: Remote - LATAM"},
		{name: "brazil", location: "Brazil", want: model.EligibleYes},
		{name: "brasil pt", location: "Remoto - Brasil", want: model.EligibleYes},
		{name: "sao paulo", location: "São Paulo, SP", want: model.EligibleYes},
		{name: "worldwide", location: "Worldwide", want: model.EligibleYes},
		{name: "anywhere", location: "Anywhere", remote: true, want: model.EligibleYes},
		{name: "global", location: "Remote, Global", want: model.EligibleYes},
		{name: "remote - any", location: "Remote - Any", want: model.EligibleYes},
		{name: "south america", location: "South America", want: model.EligibleYes},
		{name: "latin america", location: "Remote in Latin America", want: model.EligibleYes},
		{name: "utc-3", location: "Remote (UTC-3 to UTC+1)", want: model.EligibleYes},
		{name: "gmt-03:00", location: "", desc: "We work in GMT-03:00 hours.", remote: true, want: model.EligibleYes, evidence: "GMT-03:00"},
		{name: "brt", location: "Remote (BRT)", want: model.EligibleYes},

		{name: "us only", location: "Remote - US only", remote: true, want: model.EligibleNo},
		{name: "remote (us)", location: "Remote (US)", remote: true, want: model.EligibleNo},
		{name: "usa only", location: "USA Only", want: model.EligibleNo},
		{name: "eu only", location: "Remote, EU only", want: model.EligibleNo},
		{name: "uk only", location: "UK-only", want: model.EligibleNo},
		{name: "canada only", location: "Canada only", want: model.EligibleNo},
		{name: "us city on-site", location: "San Francisco, CA", want: model.EligibleNo},
		{name: "unknown city on-site", location: "Tallinn", want: model.EligibleNo, evidence: "(on-site)"},
		{name: "location united states remote", location: "United States", remote: true, want: model.EligibleNo, evidence: "Location: United States"},
		{name: "anywhere in the us", location: "Remote - Anywhere in the US", remote: true, want: model.EligibleNo},
		{name: "worldwide except brazil", location: "LATAM (excluding Brazil)", remote: true, want: model.EligibleNo},

		{name: "desc no beats generic remote", location: "Remote", remote: true, desc: "You must be located in the United States.", want: model.EligibleNo, evidence: "must be located in the United States"},
		{name: "authorized to work", location: "Remote", desc: "Candidates must be authorized to work in the US without sponsorship.", want: model.EligibleNo},
		{name: "us citizens", location: "Remote", desc: "Open to US citizens only due to contract requirements.", want: model.EligibleNo},
		{name: "security clearance", location: "Remote", desc: "Active security clearance required.", want: model.EligibleNo},
		{name: "us-based role", location: "Remote", desc: "This is a US-based role.", want: model.EligibleNo},
		{name: "us-based company hiring globally", location: "Remote", desc: "We are a US-based company hiring globally.", want: model.EligibleYes},

		{name: "desc yes beats location united states", location: "United States", remote: true, desc: "We hire in LATAM and pay in USD.", want: model.EligibleYes, evidence: "We hire in LATAM"},
		{name: "desc work from anywhere beats US location", location: "United States", remote: true, desc: "Work from anywhere — we are fully distributed.", want: model.EligibleYes},
		{name: "desc yes over desc no when specific", location: "Remote", desc: "Open to candidates in Brazil. US citizens receive a 401k.", want: model.EligibleYes},
		{name: "brazil excluded in description", location: "Remote", desc: "We hire across LATAM, except Brazil.", want: model.EligibleNo},
		{name: "work from anywhere in the us", location: "Remote", desc: "Work from anywhere in the US!", want: model.EligibleUnknown},
		{name: "hn header remote worldwide", location: "", remote: true, desc: "Acme | Backend | REMOTE (Worldwide) | $120k", want: model.EligibleYes, evidence: "REMOTE (Worldwide)"},
		{name: "evidence is the sentence", location: "Remote", desc: "We are a team of 20. You must be located in the US. We have great perks.", want: model.EligibleNo, evidence: "You must be located in the US."},
		{name: "hire across the americas", location: "Remote", desc: "We hire across the Americas.", want: model.EligibleYes},

		{name: "remote only", location: "Remote", remote: true, want: model.EligibleUnknown, evidence: "Location: Remote"},
		{name: "remote flag only", location: "", remote: true, want: model.EligibleUnknown, evidence: "Remote, no region"},
		{name: "remote flag with odd location", location: "Distributed team", remote: true, want: model.EligibleUnknown},
		{name: "remote flag with unknown place", location: "Tallinn", remote: true, want: model.EligibleUnknown, evidence: "(remote)"},
		{name: "nothing", location: "", want: model.EligibleUnknown},

		// False positives: broad words in a description are not a yes.
		{name: "global leader is not yes", location: "Remote", desc: "We are a global leader in payments used by millions worldwide.", want: model.EligibleUnknown},
		{name: "bank of the americas", location: "Remote", desc: "Our customers include Bank of Americas.", want: model.EligibleUnknown},
		{name: "us in description is not no", location: "Remote", desc: "Join us to build the future.", want: model.EligibleUnknown},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, ev := Eligibility(c.location, c.desc, c.remote)
			if got != c.want {
				t.Errorf("Eligibility(%q, %q, %v) = %q (%q), want %q", c.location, c.desc, c.remote, got, ev, c.want)
			}
			if c.evidence != "" && !strings.Contains(ev, c.evidence) {
				t.Errorf("evidence = %q, want containing %q", ev, c.evidence)
			}
		})
	}
}

func TestSnippet(t *testing.T) {
	long := strings.Repeat("lorem ipsum dolor ", 10) + "we hire in LATAM only " + strings.Repeat("sit amet consectetur ", 10)
	i := strings.Index(long, "LATAM")
	got := snippet(long, i)
	if !strings.Contains(got, "LATAM") || len(got) > 140 {
		t.Errorf("snippet = %q (%d)", got, len(got))
	}
	if strings.HasPrefix(got, " ") || strings.HasSuffix(got, " ") {
		t.Errorf("snippet not trimmed: %q", got)
	}
	got = snippet("first line\n- Remote across LATAM\nthird", 20)
	if got != "Remote across LATAM" {
		t.Errorf("snippet = %q", got)
	}
	// Multibyte text near the cut must stay valid UTF-8.
	acc := strings.Repeat("ção ", 40) + "LATAM" + strings.Repeat(" ção", 40)
	got = snippet(acc, strings.Index(acc, "LATAM"))
	if !strings.Contains(got, "LATAM") || !isValidUTF8(got) {
		t.Errorf("snippet = %q", got)
	}
}

func isValidUTF8(s string) bool { return strings.ToValidUTF8(s, "�") == s }

func TestSeniority(t *testing.T) {
	cases := []struct {
		title string
		want  model.Seniority
	}{
		{"Software Engineering Intern", model.SeniorityIntern},
		{"Internship - Backend", model.SeniorityIntern},
		{"Estágio em Desenvolvimento", model.SeniorityIntern},
		{"Estagiário de TI", model.SeniorityIntern},
		{"Internal Tools Engineer", ""},
		{"International Payments Engineer", ""},
		{"Junior Backend Developer", model.SeniorityJunior},
		{"Jr. Developer", model.SeniorityJunior},
		{"Desenvolvedor Júnior", model.SeniorityJunior},
		{"Entry-Level Software Engineer", model.SeniorityJunior},
		{"New Grad Software Engineer", model.SeniorityJunior},
		{"Associate Software Engineer", model.SeniorityJunior},
		{"Software Engineer I", model.SeniorityJunior},
		{"Engineer I", model.SeniorityJunior},
		{"Software Engineer I - Remote", model.SeniorityJunior},
		{"Software Engineer II", model.SeniorityMid},
		{"Software Engineer II, Platform", model.SeniorityMid},
		{"Software Engineer II (Backend)", model.SeniorityMid},
		{"Mid-Level Backend Engineer", model.SeniorityMid},
		{"Desenvolvedor Go Pleno", model.SeniorityMid},
		{"Software Engineer III", model.SenioritySenior},
		{"Senior Software Engineer", model.SenioritySenior},
		{"Sr. Platform Engineer", model.SenioritySenior},
		{"Sr Backend Engineer", model.SenioritySenior},
		{"Desenvolvedor Sênior", model.SenioritySenior},
		{"DESENVOLVEDOR SÊNIOR", model.SenioritySenior},
		{"Engenheiro de Software Senior", model.SenioritySenior},
		{"Mid-Senior Data Engineer", model.SenioritySenior},
		{"Software Engineer IV", model.SeniorityStaff},
		{"Staff Engineer", model.SeniorityStaff},
		{"Staff+ Infrastructure Engineer", model.SeniorityStaff},
		{"Principal Engineer", model.SeniorityStaff},
		{"Tech Lead, Payments", model.SeniorityStaff},
		{"Lead Backend Engineer", model.SeniorityStaff},
		{"Senior Software Engineer, Tech Lead", model.SeniorityStaff},
		{"Senior Staff Engineer", model.SeniorityStaff},
		{"Solutions Architect", model.SeniorityStaff},
		{"Head of Engineering", model.SeniorityStaff},
		{"Software Engineer", ""},
		{"AI Engineer", ""},
		{"SRE", ""},
		{"Leadership Development Engineer", ""},
		{"Headless CMS Developer", ""},
		{"Engineer, AI/ML", ""},
	}
	for _, c := range cases {
		if got := Seniority(c.title); got != c.want {
			t.Errorf("Seniority(%q) = %q, want %q", c.title, got, c.want)
		}
	}
}

func TestContract(t *testing.T) {
	cases := []struct {
		text string
		want string
	}{
		{"This is an independent contractor position.", model.ContractContractor},
		{"Full-time contractor, paid monthly in USD", model.ContractContractor},
		{"1099 position", model.ContractContractor},
		{"Long-term B2B contract", model.ContractContractor},
		{"We sell B2B SaaS to enterprises", ""},
		{"We hire through Deel.", model.ContractEOR},
		{"Employment via Oyster HR", model.ContractEOR},
		{"Hired via Remote.com as a full-time employee", model.ContractEOR},
		{"Contratação PJ", model.ContractPJ},
		{"Regime: pessoa jurídica", model.ContractPJ},
		{"Contratação CLT com benefícios", model.ContractCLT},
		{"CLT ou PJ", model.ContractPJ},
		{"Contractor via Deel", model.ContractContractor},
		{"see https://example.com/pj/jobs", ""},
		{"Build a clt-style parser", ""},
		{"Full-time employee", ""},
		{"This is an hourly contract at $60/hr", model.ContractContractor},
		{"Contract-to-hire position", model.ContractContractor},
		{"We audit smart contract code and smart contracts", ""},
	}
	for _, c := range cases {
		if got := Contract(c.text); got != c.want {
			t.Errorf("Contract(%q) = %q, want %q", c.text, got, c.want)
		}
	}
}

func TestCurrency(t *testing.T) {
	cases := []struct {
		text string
		want string
	}{
		{"$120k - $150k", "USD"},
		{"Salary: USD 5000/month", "USD"},
		{"US$ 4.000 por mês", "USD"},
		{"R$ 12.000 a R$ 15.000", "BRL"},
		{"Faixa salarial em BRL", "BRL"},
		{"Pagamento em reais", "BRL"},
		{"R$ 10.000 + bônus de $500", "BRL"}, // "$" is not USD when R$ is present
		{"€60k-€80k", "EUR"},
		{"80.000 EUR per year", "EUR"},
		{"£70,000", "GBP"},
		{"CA$120,000", "CAD"},
		{"AU$150k", "AUD"},
		{"Competitive salary", ""},
		{"Paid in USD, benefits in R$", "USD"},
	}
	for _, c := range cases {
		if got := Currency(c.text); got != c.want {
			t.Errorf("Currency(%q) = %q, want %q", c.text, got, c.want)
		}
	}
}

func TestParseSalary(t *testing.T) {
	cases := []struct {
		text string
		want Salary
		ok   bool
	}{
		{"$120k – $150k", Salary{120000, 150000, "USD", PeriodYear}, true},
		{"$120,000 - $150,000 per year", Salary{120000, 150000, "USD", PeriodYear}, true},
		{"R$ 12.000 a R$ 15.000 /mês", Salary{12000, 15000, "BRL", PeriodMonth}, true},
		{"€60k-€80k", Salary{60000, 80000, "EUR", PeriodYear}, true},
		{"$60/hr", Salary{60, 60, "USD", PeriodHour}, true},
		{"USD 5000/month", Salary{5000, 5000, "USD", PeriodMonth}, true},
		{"$150,000", Salary{150000, 150000, "USD", PeriodYear}, true},
		{"$120-150k", Salary{120000, 150000, "USD", PeriodYear}, true},
		{"Compensation: 100k-130k USD", Salary{100000, 130000, "USD", PeriodYear}, true},
		{"$8,000 to $10,000 a month", Salary{8000, 10000, "USD", PeriodMonth}, true},
		{"R$ 9.500,50 mensal", Salary{9500.5, 9500.5, "BRL", PeriodMonth}, true},
		{"Salário: R$ 15 mil", Salary{15000, 15000, "BRL", PeriodMonth}, true},
		{"R$ 12.000", Salary{12000, 12000, "BRL", PeriodMonth}, true},
		{"US$ 4.000 - 6.000 por mês", Salary{4000, 6000, "USD", PeriodMonth}, true},
		{"$45 - $65 per hour", Salary{45, 65, "USD", PeriodHour}, true},
		{"$5,000/mo", Salary{5000, 5000, "USD", PeriodMonth}, true},
		{"£70,000 annually", Salary{70000, 70000, "GBP", PeriodYear}, true},
		{"$150k - $120k", Salary{120000, 150000, "USD", PeriodYear}, true},
		{"$4000", Salary{4000, 4000, "USD", PeriodMonth}, true},
		{"80k-100k", Salary{80000, 100000, "USD", PeriodYear}, true},

		{"5+ years of experience", Salary{}, false},
		{"We raised $50M from top investors", Salary{}, false},
		{"Backed by $2 billion fund", Salary{}, false},
		{"401(k) matching", Salary{}, false},
		{"Team of 10k engineers", Salary{}, false},
		{"Competitive salary", Salary{}, false},
		{"", Salary{}, false},
	}
	for _, c := range cases {
		got, ok := ParseSalary(c.text)
		if ok != c.ok || got != c.want {
			t.Errorf("ParseSalary(%q) = %+v, %v; want %+v, %v", c.text, got, ok, c.want, c.ok)
		}
	}
}

func TestParseAmount(t *testing.T) {
	cases := map[string]float64{
		"120,000": 120000, "12.000": 12000, "12.000,50": 12000.5, "1,200.75": 1200.75,
		"120.5": 120.5, "5,5": 5.5, "1 200": 1200, "1.000.000": 1000000, "60": 60,
	}
	for in, want := range cases {
		if got, ok := parseAmount(in); !ok || got != want {
			t.Errorf("parseAmount(%q) = %v, %v; want %v", in, got, ok, want)
		}
	}
	if _, ok := parseAmount(""); ok {
		t.Error("parseAmount(\"\") should fail")
	}
}

func TestInferPeriod(t *testing.T) {
	cases := []struct {
		amount   float64
		currency string
		want     string
	}{
		{60, "USD", PeriodHour},
		{5000, "USD", PeriodMonth},
		{120000, "USD", PeriodYear},
		{15000, "BRL", PeriodMonth},
		{180000, "BRL", PeriodYear},
	}
	for _, c := range cases {
		if got := InferPeriod(c.amount, c.currency); got != c.want {
			t.Errorf("InferPeriod(%v, %s) = %s, want %s", c.amount, c.currency, got, c.want)
		}
	}
}

func TestToUSDYear(t *testing.T) {
	cfg := profile.DefaultConfig() // BRL 5.0, EUR 0.92
	cases := []struct {
		amount   float64
		currency string
		period   string
		want     int
		ok       bool
	}{
		{120000, "USD", PeriodYear, 120000, true},
		{5000, "USD", PeriodMonth, 60000, true},
		{60, "USD", PeriodHour, 124800, true},
		{15000, "BRL", PeriodMonth, 36000, true},
		{15000, "brl", PeriodMonth, 36000, true},
		{92000, "EUR", PeriodYear, 100000, true},
		{1000, "GBP", PeriodYear, 0, false},
		{1000, "USD", "week", 0, false},
	}
	for _, c := range cases {
		got, ok := ToUSDYear(c.amount, c.currency, c.period, cfg)
		if got != c.want || ok != c.ok {
			t.Errorf("ToUSDYear(%v, %s, %s) = %d, %v; want %d, %v", c.amount, c.currency, c.period, got, ok, c.want, c.ok)
		}
	}
}

func TestFamily(t *testing.T) {
	cases := []struct {
		title string
		want  string
	}{
		{"Platform Engineer", model.FamilyPlatform},
		{"Senior Data Platform Engineer", model.FamilyPlatform},
		{"Infrastructure Engineer", model.FamilyInfra},
		{"Site Reliability Engineer", model.FamilyInfra},
		{"SRE II", model.FamilyInfra},
		{"DevOps Engineer", model.FamilyInfra},
		{"Cloud Engineer", model.FamilyInfra},
		{"SRE, Backend Services", model.FamilyInfra},
		{"Developer Tools Engineer", model.FamilyDevtools},
		{"DevTools Engineer", model.FamilyDevtools},
		{"Software Engineer, DX", model.FamilyDevtools},
		{"Developer Experience Engineer", model.FamilyDevtools},
		{"Internal Tools Engineer", model.FamilyDevtools},
		{"Data Engineer", model.FamilyData},
		{"Analytics Engineer", model.FamilyData},
		{"Machine Learning Engineer", model.FamilyData},
		{"Frontend Engineer", model.FamilyFrontend},
		{"Front-End Developer", model.FamilyFrontend},
		{"Backend Engineer", model.FamilyBackend},
		{"Back-end Developer (Go)", model.FamilyBackend},
		{"Software Engineer, Back End", model.FamilyBackend},
		{"Backend Engineer, Web3", model.FamilyBackend},
		{"Blockchain Engineer", model.FamilyWeb3},
		{"Smart Contract Engineer", model.FamilyWeb3},
		{"Protocol Engineer", model.FamilyWeb3},
		{"iOS Engineer", model.FamilyMobile},
		{"Android Developer", model.FamilyMobile},
		{"Mobile Engineer", model.FamilyMobile},
		{"React Native Developer", model.FamilyMobile},
		{"Full Stack Engineer", model.FamilyBackend},
		{"Software Engineer", model.FamilyBackend},
		{"Product Designer", ""},
		{"Bios Firmware Engineer", ""},
		{"Infrared Sensor Engineer", ""},
	}
	for _, c := range cases {
		if got := Family(c.title); got != c.want {
			t.Errorf("Family(%q) = %q, want %q", c.title, got, c.want)
		}
	}
}

func TestInterviewHints(t *testing.T) {
	cases := []struct {
		desc string
		want []string
	}{
		{"Our process: intro call, take-home exercise, system design interview.", []string{model.TrackSystemDesign, model.TrackCodeReview}},
		{"We do a take home and a pair programming session.", []string{model.TrackLiveCoding, model.TrackCodeReview}},
		{"Live coding (60 min) then a systems design round.", []string{model.TrackLiveCoding, model.TrackSystemDesign}},
		{"You'll take home a great salary.", []string{model.TrackCodeReview}}, // documented limitation
		{"No leetcode.", nil},
	}
	for _, c := range cases {
		if got := InterviewHints(c.desc); !reflect.DeepEqual(got, c.want) {
			t.Errorf("InterviewHints(%q) = %v, want %v", c.desc, got, c.want)
		}
	}
}

func TestTags(t *testing.T) {
	cases := []struct {
		name    string
		raw     model.RawJob
		company *model.Company
		desc    string
		want    []string
	}{
		{name: "nothing", want: []string{}},
		{name: "company and raw tags are kept", raw: model.RawJob{Tags: []string{"fintech", "b"}}, company: &model.Company{Tags: []string{"b", "a"}}, want: []string{"a", "b", "fintech"}},
		{name: "yc company tag", company: &model.Company{Tags: []string{"yc"}}, want: []string{"early-stage", "yc"}},
		{name: "raw series-a tag", raw: model.RawJob{Tags: []string{"series-a"}}, want: []string{"early-stage", "series-a"}},
		{name: "seed stage text", desc: "We are a seed-stage startup.", want: []string{"early-stage"}},
		{name: "series a text", desc: "We just closed our Series A.", want: []string{"early-stage"}},
		{name: "pre-seed", desc: "Pre-seed, 4 people.", want: []string{"early-stage"}},
		{name: "yc batch in company name", raw: model.RawJob{Company: "Acme (YC W24)"}, want: []string{"early-stage"}},
		{name: "seed data is not early stage", desc: "Write scripts to seed data into Postgres. Series of talks.", want: []string{}},
		{name: "web3", desc: "We build smart contracts on Ethereum.", want: []string{"web3"}},
		{name: "crypto", desc: "A crypto exchange.", want: []string{"web3"}},
		{name: "cryptography is not web3", desc: "Strong background in cryptography.", want: []string{}},
		{name: "web3 title", raw: model.RawJob{Title: "Blockchain Engineer"}, want: []string{"web3"}},
		{name: "open source", desc: "We are an open-source company.", want: []string{"open-source"}},
		{name: "oss", desc: "Contribute to our OSS projects.", want: []string{"open-source"}},
		{name: "hq br from company tag", company: &model.Company{Tags: []string{"hq:BR"}}, want: []string{"hq:BR"}},
		{name: "hq br from gupy", raw: model.RawJob{Source: "gupy"}, want: []string{"hq:BR"}},
		{name: "hq br from company source", company: &model.Company{Source: "gupy"}, want: []string{"hq:BR"}},
		{name: "hq br from extra", raw: model.RawJob{Source: "github", Extra: map[string]string{"country": "Brazil"}}, want: []string{"hq:BR"}},
		{name: "tz pst", desc: "You need at least 4 hours of overlap with PST.", want: []string{"tz:-8"}},
		{name: "tz pacific time", desc: "Working hours aligned with Pacific Time.", want: []string{"tz:-8"}},
		{name: "tz est", desc: "Must be available during EST business hours.", want: []string{"tz:-5"}},
		{name: "tz eastern time", desc: "Overlap with Eastern Time required", want: []string{"tz:-5"}},
		{name: "tz cet", desc: "Core hours are 10:00-15:00 CET.", want: []string{"tz:+1"}},
		{name: "tz london", desc: "Overlap with London hours.", want: []string{"tz:0"}},
		{name: "tz utc", desc: "Overlap of 4 hours with UTC.", want: []string{"tz:0"}},
		{name: "tz utc offset", desc: "Team works within UTC-3 to UTC+1 hours.", want: []string{"tz:+1", "tz:-3"}},
		{name: "tz no context", desc: "Founded in London in 2020.", want: []string{}},
		{name: "eastern europe is not a tz", desc: "Our working hours span Eastern Europe.", want: []string{}},
		{name: "pt-br is a language", desc: "Working language: PT-BR and English.", want: []string{}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := Tags(c.raw, c.company, c.desc)
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("Tags = %v, want %v", got, c.want)
			}
		})
	}
}

func TestSlugify(t *testing.T) {
	cases := map[string]string{
		"Acme Labs, Inc.":  "acme-labs-inc",
		"São Paulo Tech":   "sao-paulo-tech",
		"  --Weird__Name ": "weird-name",
		"Ação & Reação":    "acao-reacao",
		"":                 "",
	}
	for in, want := range cases {
		if got := Slugify(in); got != want {
			t.Errorf("Slugify(%q) = %q, want %q", in, got, want)
		}
	}
}
