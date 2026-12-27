// Design: website/AI.md -- the homepage's ring of the last year of commits
package reporewrite

import (
	"strings"
	"testing"
	"time"
)

// VALIDATES: the year holds the 365 days that end on the day asked for, and
// moves on by one day when that day does. The fixture commits on 10 and 12
// August 2026.
// PREVENTS: a year that keeps its first start and grows, or counts a commit on
// the wrong day.
func TestTheLastYearEndsTodayAndMovesOnEachDay(t *testing.T) {
	repository := activityTestRepository(t)
	today := time.Date(2027, time.August, 10, 18, 30, 0, 0, time.UTC)
	year, err := MeasureLastYear(repository, today)
	if err != nil {
		t.Fatal(err)
	}
	if want := time.Date(2026, time.August, 11, 0, 0, 0, 0, time.UTC); !year.Start.Equal(want) {
		t.Errorf("the year starts on %s, want %s", year.Start, want)
	}
	if len(year.Commits) != ActivityYearDays {
		t.Fatalf("the year holds %d days, want %d", len(year.Commits), ActivityYearDays)
	}
	for index, commits := range year.Commits {
		want := 0
		if index == 1 { // 12 August 2026
			want = 1
		}
		if commits != want {
			t.Errorf("day %d holds %d commits, want %d", index, commits, want)
		}
	}

	next, err := MeasureLastYear(repository, today.AddDate(0, 0, 1))
	if err != nil {
		t.Fatal(err)
	}
	if next.Commits[0] != 1 || !next.Start.Equal(year.Start.AddDate(0, 0, 1)) {
		t.Errorf("a day later the year starts on %s with %d commits, want 12 August 2026 with 1", next.Start, next.Commits[0])
	}
}

// VALIDATES: a history that begins inside the year is refused with the command
// that completes a shallow clone, and one that begins on its first day is not.
// PREVENTS: a shallow clone drawing its missing commits as idle days.
func TestTheLastYearRefusesAHistoryThatBeginsInsideIt(t *testing.T) {
	repository := activityTestRepository(t)
	if _, err := MeasureLastYear(repository, time.Date(2027, time.August, 9, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Errorf("a history that begins on the year's first day was refused: %v", err)
	}
	_, err := MeasureLastYear(repository, time.Date(2027, time.August, 8, 0, 0, 0, 0, time.UTC))
	if err == nil || !strings.Contains(err.Error(), "git fetch --unshallow") {
		t.Errorf("a history one day short answered %v, want a refusal naming git fetch --unshallow", err)
	}
}
