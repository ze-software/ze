// Design: docs/architecture/testing/interop.md -- the frr-software-version scenario.
// Related: check_special.go -- specialCheckers registry entry.
// Related: ../../../component/bgp/plugins/softver/softver.go -- the encoder under test.
package bgp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/interoplab"
)

// zeSoftwareVersion is the version string ze advertises, a copy of
// softver.ZeVersion. TestZeSoftwareVersionMatchesProducer compares the two.
const zeSoftwareVersion = "Ze/0.1.0"

// frrReceivedVersionKey is the field FRR's `show bgp neighbor <ip> json`
// writes the peer's Software Version capability under (bgpd/bgp_vty.c).
const frrReceivedVersionKey = "receivedSoftwareVersion"

// checkSoftwareVersionFRR drives the owner decision D-13 against FRR 10.7.1.
// ze's peer legacy sends the length-prefixed form over IPv4 and ze's peer
// draft the draft's bare form over IPv6, so one ze and one FRR hold both
// sessions. Both are configured from startup; this scenario compares encodings
// and does not exercise capability replacement by reload.
//
// FRR 10.7.1 bgp_capability_software_version (bgpd/bgp_open.c) accepts both
// forms: it reads the first value octet as an inner length only when that
// octet plus one equals the capability length, which holds for the legacy form
// alone, and otherwise takes the whole capability value as the string. FRR
// 10.3.1 refused the bare form with NOTIFICATION 2/0; 10.7.1 must instead
// reach Established on both sessions and store "Ze/0.1.0" from each. FRR reads
// either form to the same string, so the draft session proves FRR accepts the
// bare form and reads ze's whole version from it, not which form ze sent: a
// truncated, padded or misframed version fails its comparison.
func checkSoftwareVersionFRR(ctx context.Context, check *interoplab.CheckContext) error {
	if !check.Network.IPv4.IsValid() {
		return errors.New("software-version scenario has no selected IPv4 network")
	}
	if !check.Network.IPv6.IsValid() {
		return errors.New("software-version scenario has no selected IPv6 network")
	}
	if err := requireFRRShowsZeVersion(ctx, check.Lab, networkHostAddress(check.Network, 2), "legacy form"); err != nil {
		return err
	}
	return requireFRRShowsZeVersion(ctx, check.Lab, networkHostAddress6(check.Network, 2), "draft form")
}

// requireFRRShowsZeVersion waits for FRR's session with ze's address to reach
// Established, then requires FRR to show the version ze sent on it.
func requireFRRShowsZeVersion(ctx context.Context, lab interoplab.CheckerLab, zeAddress, form string) error {
	var command textbuf.Buffer
	session := []string{cmdVtysh, "-c", command.Str("show bgp neighbor ").Str(zeAddress).Str(" json").String()}
	if err := waitJSONFields(ctx, lab, peerFRR, session, 90*time.Second,
		map[string]string{frrSessionStateKey: stateEstablished}, nil); err != nil {
		return fmt.Errorf("%s: FRR never reached Established with ze at %s: %w", form, zeAddress, err)
	}
	answer, err := lab.Query(ctx, peerFRR, session, nil)
	if err != nil {
		return fmt.Errorf("%s: read FRR neighbor %s: %w", form, zeAddress, err)
	}
	version, ok := frrReceivedSoftwareVersion(answer)
	if !ok {
		return fmt.Errorf("%s: FRR shows no software version received from ze at %s:\n%s", form, zeAddress, interoplab.OutputExcerpt(answer))
	}
	if version != zeSoftwareVersion {
		return fmt.Errorf("%s: FRR shows ze's version as %q, want %q", form, version, zeSoftwareVersion)
	}
	return nil
}

// frrReceivedSoftwareVersion reads the version FRR received from ze out of
// `show bgp neighbor <ip> json`, and reports false when FRR holds none.
func frrReceivedSoftwareVersion(output string) (string, bool) {
	var document any
	if err := json.Unmarshal([]byte(output), &document); err != nil {
		return "", false
	}
	value, ok := findJSONField(document, frrReceivedVersionKey)
	if !ok {
		return "", false
	}
	version, ok := value.(string)
	return version, ok
}
