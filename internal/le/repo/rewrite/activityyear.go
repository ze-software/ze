// Design: website/AI.md -- the homepage's ring of the last year of commits
// Related: activitymeasure.go measures the calendar of the activity page.
package reporewrite

import (
	"fmt"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/opererr"
)

// ActivityYearDays is how many days MeasureLastYear answers.
const ActivityYearDays = 365

// ActivityYear is the commits of each day of one full year.
type ActivityYear struct {
	// Start is the first day, a UTC date.
	Start time.Time
	// Commits holds one count for each of ActivityYearDays days from Start.
	Commits []int
}

// MeasureLastYear counts the commits of each of the ActivityYearDays days that
// end on today, on the checked-out ref, by the UTC day of their author time, as
// MeasureCommittedActivity does. The year moves on by one day each day, so it
// is always a full one.
//
// It refuses a history whose first commit is later than that year's first day.
// A shallow clone is one, and its missing commits would draw as idle days.
func MeasureLastYear(root string, today time.Time) (ActivityYear, error) {
	output, err := runGit(root, true, "log", "--pretty=format:%at", "HEAD", "--")
	if err != nil {
		return ActivityYear{}, err
	}
	start := dateOnly(today.UTC()).AddDate(0, 0, 1-ActivityYearDays)
	counts := map[time.Time]int{}
	var first time.Time
	for stamp := range strings.FieldsSeq(output) {
		day, err := activityCommitDay(stamp, true)
		if err != nil {
			return ActivityYear{}, err
		}
		if len(counts) == 0 || day.Before(first) {
			first = day
		}
		counts[day]++
	}
	if len(counts) == 0 {
		return ActivityYear{}, fmt.Errorf("git answered no commit in %s", root)
	}
	if first.After(start) {
		return ActivityYear{}, opererr.New(
			"the Git history here begins on "+first.Format(dayLayout)+", after "+start.Format(dayLayout),
			"the homepage draws the commits of the last full year, and a shallow clone holds only the newest ones",
			"git fetch --unshallow")
	}
	year := ActivityYear{Start: start, Commits: make([]int, ActivityYearDays)}
	for index := range year.Commits {
		year.Commits[index] = counts[start.AddDate(0, 0, index)]
	}
	return year, nil
}
