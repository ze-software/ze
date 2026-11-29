package perfrunner

import (
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/le/interoplab"
)

// VALIDATES: the sender image is pulled, under the pull's own bound, before
// any sender starts when the daemon lacks it, and is not pulled when the
// daemon holds it; an inspect the daemon cannot answer is an error.
// METHOD: answer the image inspect absent, present and failing over the
// recorder, then read which commands readySenderImage issued.
// PREVENTS: a sender started with `docker create --pull=never` on a host that
// never pulled alpine, which fails the first measurement with "No such image".
func TestReadySenderImagePullsOnlyAnAbsentImage(t *testing.T) {
	for _, row := range []struct {
		name    string
		inspect interoplab.ProcessResult
		pulled  bool
		failed  bool
	}{
		{name: "absent", inspect: interoplab.ProcessResult{ExitCode: 1, Stderr: "Error response from daemon: No such image: " + senderImage}, pulled: true},
		{name: "present", inspect: interoplab.ProcessResult{Stdout: "sha256:alpine\n"}},
		{name: "daemon silent", inspect: interoplab.ProcessResult{ExitCode: 1, Stderr: "Cannot connect to the Docker daemon"}, failed: true},
	} {
		t.Run(row.name, func(t *testing.T) {
			runner, recorder := fixtureRunner(t, io.Discard)
			recorder.answer = func(argv []string) (interoplab.ProcessResult, error) {
				if argv[1] == "image" && argv[2] == "inspect" {
					return row.inspect, nil
				}
				return interoplab.ProcessResult{}, nil
			}
			err := runner.readySenderImage(t.Context())
			if (err != nil) != row.failed {
				t.Fatalf("readySenderImage = %v, want failure %v", err, row.failed)
			}
			pulled := slices.ContainsFunc(recorder.recorded(), func(joined string) bool {
				return strings.HasPrefix(joined, "docker pull ") && strings.HasSuffix(joined, " "+senderImage)
			})
			if pulled != row.pulled {
				t.Errorf("pulled = %v, want %v: %q", pulled, row.pulled, recorder.recorded())
			}
		})
	}
}
