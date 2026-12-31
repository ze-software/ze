// Design: docs/functional-tests.md — process orchestration, waiting for a daemon state on its metrics endpoint
// Related: daemon_await_answer_fixture.go — the same barrier over SSH
// Related: register_daemon_await_answer.go — the registration of this barrier

package fixture

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"
)

// awaitMetricDelay spaces the scrapes.
const awaitMetricDelay = 250 * time.Millisecond

// daemonAwaitMetric scrapes a Prometheus endpoint until one answer has every
// given line, and enters no command. So it proves what a monitoring system reads
// from a router that nobody is logged in to.
//
// Arguments: <url> <line> [<line>...]. A line is a whole sample, as
// `name{label="value"} 1`. The wait ends when the lines are there, or on its
// budget, a share of the test's own (WaitBudget), with an error that quotes the
// samples of the metrics the lines name.
func daemonAwaitMetric(ctx context.Context, args []string) error {
	if len(args) < 2 {
		return errors.New("usage: daemon/await-metric <url> <line> [<line>...]")
	}
	url, wanted := args[0], args[1:]
	if slices.Contains(wanted, "") {
		return errors.New("daemon/await-metric: an empty line matches any answer")
	}
	waitCtx, cancel := context.WithTimeout(ctx, WaitBudget(50, 30*time.Second))
	defer cancel()

	var samples []string
	var scrapeErr error
	held := Poll(waitCtx, WaitAttempts(50, awaitMetricDelay, 120), awaitMetricDelay, func() bool {
		body, err := scrapeMetrics(waitCtx, url)
		if err != nil {
			// A scrape that the end of the budget canceled says nothing new.
			if waitCtx.Err() == nil {
				scrapeErr = err
			}
			return false
		}
		samples, scrapeErr = strings.Split(body, "\n"), nil
		return !slices.ContainsFunc(wanted, func(line string) bool { return !slices.Contains(samples, line) })
	})
	if held {
		fmt.Fprintln(os.Stderr, "OK: "+url+" has "+strings.Join(wanted, " and "))
		return nil
	}
	if scrapeErr != nil {
		return fmt.Errorf("%s never had %q: the last scrape failed: %w", url, wanted, scrapeErr)
	}
	return fmt.Errorf("%s never had %q: the last scrape has %q", url, wanted, samplesOf(samples, wanted))
}

// samplesOf answers the samples of the metrics that wanted names.
func samplesOf(samples, wanted []string) []string {
	return slices.DeleteFunc(slices.Clone(samples), func(sample string) bool {
		return !slices.ContainsFunc(wanted, func(line string) bool {
			name, _, _ := strings.Cut(line, "{")
			return strings.HasPrefix(sample, name)
		})
	})
}

// scrapeMetrics answers the body of one scrape of url.
func scrapeMetrics(ctx context.Context, url string) (string, error) {
	scrapeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(scrapeCtx, http.MethodGet, url, http.NoBody)
	if err != nil {
		return "", fmt.Errorf("read the url: %w", err)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return "", fmt.Errorf("scrape: %w", err)
	}
	defer response.Body.Close() //nolint:errcheck // the body is read
	if response.StatusCode != http.StatusOK {
		return "", fmt.Errorf("scrape: the endpoint answered %s", response.Status)
	}
	body, err := io.ReadAll(response.Body)
	if err != nil {
		return "", fmt.Errorf("read the scrape: %w", err)
	}
	return string(body), nil
}
