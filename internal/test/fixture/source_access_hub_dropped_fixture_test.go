package fixture

import "testing"

// VALIDATES: the running config passes with the hub's client test-remote alone.
// PREVENTS: a dropped client, a kept server or a kept list read as the state
// that the daemon reports for a hub it did not start.
func TestJudgeSourceAccessHubDropped(t *testing.T) {
	cases := []struct {
		name    string
		running string
		want    string
	}{
		{"client alone", `{"bus":{"hub":{"client":{"test-remote":{"port":1}}}}}`, ""},
		{"another client", `{"bus":{"hub":{"client":{"other":{}}}}}`, "lost its client test-remote"},
		{"no client", `{"bus":{"hub":{}}}`, "lost its client test-remote"},
		{"no hub", `{"bus":{"endpoint":{}}}`, "holds no bus hub"},
		{"no bus", `{}`, "holds no bus hub"},
		{"server kept", `{"bus":{"hub":{"client":{"test-remote":{}},"server":{"local":{}}}}}`, "still holds a server"},
		{"empty server kept", `{"bus":{"hub":{"client":{"test-remote":{}},"server":{}}}}`, "still holds a server"},
		{"list kept", `{"bus":{"hub":{"client":{"test-remote":{}},"allow-from":["@missing"]}}}`, "still holds allow-from"},
		{"not JSON", `error: no daemon`, "decode the running config"},
		{"text after the JSON", `{"bus":{"hub":{"client":{"test-remote":{}}}}} warning`, "decode the running config"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			wantSourceJudgment(t, judgeSourceAccessHubDropped([]byte(c.running)), c.want)
		})
	}
}

// VALIDATES: the check takes no argument.
// PREVENTS: a .ci that names a client the check never looks for.
func TestSourceAccessHubDroppedRefusesArguments(t *testing.T) {
	err := sourceAccessHubDropped(t.Context(), []string{"test-remote"})
	wantSourceError(t, err, "usage: plugin/source-access-hub-dropped")
}
