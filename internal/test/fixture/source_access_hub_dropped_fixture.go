// Design: docs/functional-tests.md -- service clients that read what a daemon serves
// Related: register_source_access_hub_dropped.go -- the registration of this check

package fixture

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// sourceAccessHubConfig is what `show config running | json` holds of the
// plugin hub. An absent entry stays nil.
type sourceAccessHubConfig struct {
	Bus struct {
		Hub *struct {
			Client    map[string]json.RawMessage `json:"client"`
			Server    json.RawMessage            `json:"server"`
			AllowFrom json.RawMessage            `json:"allow-from"`
		} `json:"hub"`
	} `json:"bus"`
}

// sourceAccessHubDropped runs `plugin/source-access-hub-dropped`. It reads the
// running config once and requires the hub's client test-remote in it, with no
// server and no allow-from beside it.
func sourceAccessHubDropped(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return fmt.Errorf("unexpected argument %q; usage: plugin/source-access-hub-dropped", args[0])
	}
	code, stdout, stderr, err := runCaptured(ctx, os.Environ(), "", "ze", "cli", "-c", "show config running | json")
	if err != nil {
		return fmt.Errorf("run show config running: %w", err)
	}
	if code != 0 {
		return fmt.Errorf("show config running exited %d: %s%s", code, stdout, stderr)
	}
	if err := judgeSourceAccessHubDropped([]byte(stdout)); err != nil {
		return fmt.Errorf("%w; the running config is %s", err, stdout)
	}
	var tb textbuf.Buffer
	return tb.Str("OK: bus hub holds client test-remote, no server and no allow-from\n").StdOut()
}

// judgeSourceAccessHubDropped judges the JSON of the running config.
func judgeSourceAccessHubDropped(running []byte) error {
	var config sourceAccessHubConfig
	if err := json.Unmarshal(running, &config); err != nil {
		return fmt.Errorf("decode the running config: %w", err)
	}
	hub := config.Bus.Hub
	if hub == nil {
		return errors.New("the running config holds no bus hub")
	}
	if _, held := hub.Client["test-remote"]; !held {
		return errors.New("bus hub lost its client test-remote")
	}
	if hub.Server != nil {
		return fmt.Errorf("bus hub still holds a server: %s", hub.Server)
	}
	if hub.AllowFrom != nil {
		return fmt.Errorf("bus hub still holds allow-from: %s", hub.AllowFrom)
	}
	return nil
}
