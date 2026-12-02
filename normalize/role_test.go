package normalize

import "testing"

func TestIsEngineeringRole(t *testing.T) {
	yes := []string{
		"Software Engineer, Compute", "Senior Backend Developer", "Site Reliability Engineer",
		"Platform Engineer - Compute", "Member of Technical Staff, Financial Data", "DevOps",
		"Engenheiro de Software Pleno", "Desenvolvedora Back-end", "Staff Architect",
		"Engineering Manager, Dashboard", "Product Security Engineer", "Associate Software Engineer",
		"Growth Engineer", "Data Scientist",
		// "Brand" in a team name is not a brand designer.
		"Engineering Manager, Brand Safety & Verification",
	}
	no := []string{
		"Provider Experience Associate", "Legislative Counsel", "Strategic Growth Executive",
		"Account Executive, Majors", "Sales Engineer", "Customer Support Engineer",
		"Solutions Engineer", "Forward-Deployed Engineer", "Partner Solutions Engineer",
		"Product Manager, Observability", "Senior Brand Designer", "Technical Recruiter",
		"Senior Technical Account Manager", "Head of Solutions Architecture, EMEA",
		"Developer Relations", "Developer Advocate",
		// From real postings: the title borrows "developer", "engineer" or
		// "architect" for a role that does not build software.
		"Sr. Director, Developer GTM", "GTM AI Engineer", "Executive Assistant - Developer Platform",
		"Demo Architect, EMEA", "Compliance Engineer",
		"Response Engineer - Cloudflare Managed Defense Center (CMDC)",
		"Data Center Operations Engineer", "Engineering Manager, Data Center Operations",
	}
	for _, title := range yes {
		if !IsEngineeringRole(title) {
			t.Errorf("%q should be an engineering role", title)
		}
	}
	for _, title := range no {
		if IsEngineeringRole(title) {
			t.Errorf("%q should not be an engineering role", title)
		}
	}
}

func TestMinYears(t *testing.T) {
	cases := map[string]int{
		"You have 5+ years of experience building APIs":               5,
		"3-5 years of professional experience":                        3,
		"At least 4 years of backend engineering experience":          4,
		"Mínimo de 2 anos de experiência com Go":                      2,
		"7+ years experience; 3+ years of experience with Kubernetes": 3,
		"We have been in business for 25 years of experience":         0,
		"Join a 10 years old company":                                 0,
		"":                                                            0,
	}
	for text, want := range cases {
		if got := MinYears(text); got != want {
			t.Errorf("MinYears(%q) = %d, want %d", text, got, want)
		}
	}
}
