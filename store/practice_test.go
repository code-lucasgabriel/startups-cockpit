package store

import (
	"errors"
	"testing"
	"time"

	"github.com/code-lucasgabriel/startups-cockpit/model"
)

func TestMergeImportedOncePerDay(t *testing.T) {
	s := openMem(t)
	day := time.Date(2026, 12, 14, 17, 23, 0, 0, time.UTC)
	ev := func(item string, at time.Time) model.Evidence {
		return model.Evidence{TrackID: model.TrackLiveCoding, ItemID: item, At: at, Source: model.PlatformLeetCode}
	}
	n, err := s.MergeImported([]model.Evidence{ev("two-sum", day), ev("3sum", day)})
	if err != nil || n != 2 {
		t.Fatalf("first merge = %d, %v", n, err)
	}
	// The same solve again, a second accept the same day, and one the next
	// day: only the next day's is new.
	n, err = s.MergeImported([]model.Evidence{ev("two-sum", day), ev("two-sum", day.Add(time.Hour)), ev("two-sum", day.Add(24*time.Hour))})
	if err != nil || n != 1 {
		t.Fatalf("second merge = %d, %v", n, err)
	}
	// Manual evidence the same day does not block an imported one.
	if _, err := s.AddEvidence(model.Evidence{TrackID: model.TrackLiveCoding, ItemID: "valid-anagram", At: day}); err != nil {
		t.Fatal(err)
	}
	if n, err := s.MergeImported([]model.Evidence{ev("valid-anagram", day)}); err != nil || n != 1 {
		t.Fatalf("merge after manual = %d, %v", n, err)
	}
	got, err := s.ImportedItems(model.PlatformLeetCode, model.TrackLiveCoding)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || !got["two-sum"] || !got["3sum"] || !got["valid-anagram"] {
		t.Errorf("imported items = %v", got)
	}
	if got, _ := s.ImportedItems(model.PlatformCSES, model.TrackLiveCoding); len(got) != 0 {
		t.Errorf("other source = %v", got)
	}
}

func TestRecordPracticeSyncHandle(t *testing.T) {
	s := openMem(t)
	must(t, s.SavePracticeAccount(model.PlatformLeetCode, "typo-name", "cookie", false))
	at := time.Date(2026, 12, 14, 18, 0, 0, 0, time.UTC)
	must(t, s.RecordPracticeSync(model.PlatformLeetCode, at, 2, 2, 0, "real-name", nil))
	// A sync that does not report a name keeps the one stored; a failed one
	// changes only the error.
	must(t, s.RecordPracticeSync(model.PlatformLeetCode, at, 3, 3, 0, "", nil))
	must(t, s.RecordPracticeSync(model.PlatformLeetCode, at, 9, 9, 0, "other", errors.New("boom")))
	accts, err := s.ListPracticeAccounts()
	if err != nil || len(accts) != 1 {
		t.Fatalf("accounts = %v, %v", accts, err)
	}
	if a := accts[0]; a.Handle != "real-name" || a.Solved != 3 || a.SyncError != "boom" {
		t.Errorf("account = %+v", a)
	}
}
