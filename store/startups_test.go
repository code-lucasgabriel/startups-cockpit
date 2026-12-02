package store

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/code-lucasgabriel/startups-cockpit/model"
)

func TestStartups(t *testing.T) {
	s := openMem(t)
	day := time.Date(2026, 11, 3, 10, 0, 0, 0, time.UTC)
	r := model.Startup{
		ID: "vereda", Name: "Vereda", Stage: "seed", Amount: "R$ 30 milhões", Brazil: true,
		Headline: "Vereda capta R$ 30 milhões em rodada seed", NewsURL: "https://news.example/1", Outlet: "Startups",
		RoundAt: day, FirstSeen: day,
	}
	isNew, err := s.SaveRound(r)
	if err != nil || !isNew {
		t.Fatalf("new=%v err=%v", isNew, err)
	}
	got, err := s.GetStartup("vereda")
	must(t, err)
	if got.Status != model.LeadNew || !got.RoundAt.Equal(day) || got.Amount != "R$ 30 milhões" || !got.Brazil {
		t.Fatalf("got %+v", got)
	}

	// The user's edits and the contacts survive a newer and an older round.
	got.Domain, got.DomainSure, got.Status, got.Notes = "vereda.com.br", true, model.LeadContacted, "falei com a Ana"
	got.Emails = []model.Contact{{Email: "vagas@vereda.com.br", Kind: model.ContactHiring, Page: "https://vereda.com.br/"}}
	got.CheckedAt, got.ContactedAt = day.Add(time.Hour), day.Add(2*time.Hour)
	must(t, s.PutStartup(got))
	newer := r
	newer.RoundAt, newer.Stage, newer.Amount, newer.Investors = day.AddDate(0, 0, 5), "series-a", "R$ 80 milhões", []string{"Kaszek"}
	if isNew, err := s.SaveRound(newer); err != nil || isNew {
		t.Fatalf("new=%v err=%v", isNew, err)
	}
	older := r
	older.RoundAt, older.Investors = day.AddDate(0, 0, -30), []string{"Canastra"}
	_, err = s.SaveRound(older)
	must(t, err)
	got, err = s.GetStartup("vereda")
	must(t, err)
	if got.Stage != "series-a" || got.Amount != "R$ 80 milhões" || got.Domain != "vereda.com.br" || !got.DomainSure ||
		got.Status != model.LeadContacted || got.Notes != "falei com a Ana" || len(got.Emails) != 1 ||
		!reflect.DeepEqual(got.Investors, []string{"Kaszek", "Canastra"}) || !got.ContactedAt.Equal(day.Add(2*time.Hour)) {
		t.Fatalf("got %+v", got)
	}

	_, err = s.SaveRound(model.Startup{ID: "khal", Name: "Khal", RoundAt: day.AddDate(0, 0, 1)})
	must(t, err)
	_, err = s.SaveRound(model.Startup{ID: "gone", Name: "Gone", RoundAt: day, Status: model.LeadDiscarded})
	must(t, err)
	list, err := s.ListStartups()
	must(t, err)
	if len(list) != 3 || list[0].ID != "vereda" || list[1].ID != "khal" {
		t.Fatalf("list = %+v", list)
	}
	// Never-checked first, discarded never; vereda was checked after the cutoff.
	todo, err := s.StartupsToCheck(day.Add(30*time.Minute), 10)
	must(t, err)
	if len(todo) != 1 || todo[0].ID != "khal" {
		t.Fatalf("todo = %+v", todo)
	}
	todo, err = s.StartupsToCheck(day.Add(3*time.Hour), 10)
	must(t, err)
	if len(todo) != 2 || todo[0].ID != "khal" || todo[1].ID != "vereda" {
		t.Fatalf("todo = %+v", todo)
	}
	if _, err := s.GetStartup("nope"); !errors.Is(err, ErrNotFound) {
		t.Errorf("err = %v", err)
	}
	if _, err := s.SaveRound(model.Startup{}); err == nil {
		t.Error("empty startup should fail")
	}
}
