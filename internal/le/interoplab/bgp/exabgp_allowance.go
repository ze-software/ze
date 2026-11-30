// Design: docs/architecture/testing/interop.md -- ExaBGP wire compatibility
// Related: exabgp_case.go -- the historical release's script
//
// A declaration binds an exact release occurrence to Ze's expected observation.
// The parser and binder run during discovery and in proof mode as well, before
// the release script or its Ze expectations reach a live connection.
package bgp

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// ExaBGPAllowedWireOption introduces one reviewed wire difference.
const ExaBGPAllowedWireOption = "option=allowed-wire:"

// ExaBGPAllowedWireWindowOption names a reviewed Ze observation boundary.
const ExaBGPAllowedWireWindowOption = "option=allowed-wire-window:"

// Each accepted connection has its own budget for the whole script.
const exabgpSessionLength = 60 * time.Second

type exabgpWireAllowance struct {
	text       string
	connection int
	sequence   int
	occurrence int
	original   exabgpStep
	alternate  exabgpStep
}

// ValidateExaBGPWireAllowances checks every declaration against the release
// recording. The runner calls it only on fixtures declaring wire differences.
func ValidateExaBGPWireAllowances(path string) error {
	_, err := readExaBGPCase(path)
	return err
}

func parseWireAllowance(value string) (exabgpWireAllowance, error) {
	a := exabgpWireAllowance{text: value}
	pair, document, hasDocument := strings.Cut(value, " | json:")
	left, right, ok := strings.Cut(pair, " => ")
	if !ok {
		return a, errors.New("missing ' => ' between the original and Ze wire operands")
	}
	fields := strings.Fields(left)
	if len(fields) != 3 {
		return a, errors.New("expected POSITION OCCURRENCE ORIGINAL before ' => '")
	}
	var err error
	a.connection, a.sequence, err = exabgpCasePosition(fields[0])
	if err != nil {
		return a, err
	}
	a.occurrence, err = strconv.Atoi(fields[1])
	if err != nil {
		return a, fmt.Errorf("invalid occurrence %q: %w", fields[1], err)
	}
	if a.occurrence < 1 {
		return a, errors.New("occurrence must be a positive integer")
	}
	a.original, err = wireAllowanceOperand(fields[2])
	if err != nil {
		return a, err
	}
	a.alternate, err = wireAllowanceOperand(strings.TrimSpace(right))
	if err != nil {
		return a, err
	}
	if hasDocument {
		if !json.Valid([]byte(document)) {
			return a, errors.New("the alternate document must be valid JSON")
		}
		if !documentableFrame(a.alternate.frame) {
			return a, errors.New("the document requires a documentable alternate UPDATE")
		}
		a.alternate.wantJSON = document
	}
	if a.original.kind == exabgpStepUnspecified {
		if a.alternate.kind == exabgpStepUnspecified {
			return a, errors.New("an addition requires a concrete Ze value")
		}
		if a.occurrence != 1 {
			return a, errors.New("an addition requires occurrence 1")
		}
		return a, nil
	}
	if a.alternate.kind == exabgpStepUnspecified {
		if exabgpOpenStep(a.original) {
			return a, errors.New("an OPEN cannot be omitted from a session")
		}
		return a, nil
	}
	if a.original.kind != a.alternate.kind {
		return a, errors.New("the replacement must use the same kind of expectation as the original")
	}
	if exabgpOpenStep(a.original) != exabgpOpenStep(a.alternate) {
		return a, errors.New("an OPEN can only be substituted for another OPEN")
	}
	if overlapsWireAllowance(a.original, a.alternate) {
		return a, errors.New("this replacement already matches the release expectation: remove the allowance")
	}
	return a, nil
}

func wireAllowanceOperand(value string) (exabgpStep, error) {
	if value == "-" {
		return exabgpStep{}, nil
	}
	kind, data, ok := strings.Cut(value, ":")
	if !ok {
		return exabgpStep{}, fmt.Errorf("missing ':' after the wire operand kind in %q", value)
	}
	switch kind {
	case "raw", exabgpRouteAnnounce, exabgpRouteWithdraw:
	default:
		return exabgpStep{}, fmt.Errorf("invalid wire operand %q: use raw:<hex>, announce:<prefix>, withdraw:<prefix>, or '-'", value)
	}
	step, err := readExaBGPStep(kind, data)
	if err != nil {
		return exabgpStep{}, err
	}
	if step.kind == exabgpStepFrame {
		if int(binary.BigEndian.Uint16(step.frame[16:18])) != len(step.frame) {
			return exabgpStep{}, errors.New("raw operand's declared BGP length differs from its bytes")
		}
		if step.frame[18] == bgpKeepalive {
			return exabgpStep{}, errors.New("a KEEPALIVE is session maintenance, not a wire allowance expectation")
		}
	}
	return step, nil
}

func (s exabgpStep) sameExpectation(other exabgpStep) bool {
	return s.kind == other.kind && bytes.Equal(s.frame, other.frame) && s.route == other.route
}

// bindWireAllowances always verifies bindings against the pristine recording.
// Only the Ze script gets its steps annotated and its additional steps inserted.
func (c *exabgpCase) bindWireAllowances(ze bool) error {
	if len(c.allowances) == 0 {
		if c.interleavedPositives != nil {
			return errors.New("ordered-prefix requires a wire omission")
		}
		return nil
	}
	if c.allowedReason == "" {
		return errors.New("wire allowances require an allowed reason")
	}
	if c.hasAllowedError {
		return errors.New("wire allowances cannot be combined with allowed-error")
	}
	if c.notifyEachMessage {
		return errors.New("wire allowances require a walked script; notification:send-notification ignores its frame steps")
	}
	scripts := make(map[int][]exabgpStep, len(c.steps))
	for conn, original := range c.steps {
		scripts[conn] = slices.Clone(original)
	}
	for i := range c.allowances {
		a := &c.allowances[i]
		script := scripts[a.connection]
		for j := range i {
			prior := &c.allowances[j]
			if prior.connection != a.connection {
				continue
			}
			if prior.sequence != a.sequence {
				continue
			}
			if overlapsWireAllowance(prior.original, a.alternate) {
				return fmt.Errorf("ambiguous allowance: the alternate matches an earlier declaration's release expectation: %s%s", ExaBGPAllowedWireOption, a.text)
			}
			if overlapsWireAllowance(a.original, prior.alternate) {
				return fmt.Errorf("ambiguous allowance: the original matches an earlier declaration's alternate: %s%s", ExaBGPAllowedWireOption, a.text)
			}
		}
		index, err := a.binding(c.steps[a.connection])
		if err != nil {
			return fmt.Errorf("%s%s: %w", ExaBGPAllowedWireOption, a.text, err)
		}
		if a.original.kind == exabgpStepUnspecified {
			for _, step := range script {
				if step.sequence != a.sequence {
					continue
				}
				if step.allowance == nil {
					continue
				}
				if step.allowance.original.kind != exabgpStepUnspecified {
					continue
				}
				if step.sameExpectation(a.alternate) {
					return fmt.Errorf("duplicate addition: %s%s", ExaBGPAllowedWireOption, a.text)
				}
			}
			extra := a.alternate
			extra.sequence, extra.allowance = a.sequence, a
			scripts[a.connection] = append(script, extra)
			continue
		}
		if script[index].allowance != nil {
			return fmt.Errorf("duplicate binding: %s%s", ExaBGPAllowedWireOption, a.text)
		}
		if a.alternate.kind != exabgpStepUnspecified {
			if script[index].wantJSON != "" {
				if a.alternate.wantJSON == "" {
					return fmt.Errorf("replacement owes the original's document: %s%s", ExaBGPAllowedWireOption, a.text)
				}
			}
			script[index] = a.alternate
			script[index].sequence = a.sequence
		}
		script[index].allowance = a
	}
	if c.interleavedPositives != nil {
		if err := validateOrderedPrefix(scripts, c.interleavedPositives); err != nil {
			return fmt.Errorf("%sordered-prefix: %w", ExaBGPAllowedWireWindowOption, err)
		}
		if !ze {
			c.interleavedPositives = nil
		}
	}
	if ze {
		c.steps = scripts
		return orderExaBGPCase(c)
	}
	return nil
}

// The final group supplies every positive observation and the terminal occurrence.
// Additions have no position in the release order, so cannot bind that boundary.
func validateOrderedPrefix(scripts map[int][]exabgpStep, interleavedPositives map[int]bool) error {
	if len(scripts) != 1 {
		return errors.New("ordered-prefix needs one session")
	}
	steps := scripts[1]
	for _, step := range steps {
		if step.allowance != nil && step.allowance.original.kind == exabgpStepUnspecified {
			return errors.New("an addition has no position in the recorded prefix")
		}
	}
	last := steps[len(steps)-1]
	start := slices.IndexFunc(steps, func(step exabgpStep) bool { return step.sequence == last.sequence })
	group := steps[start:]
	if !slices.ContainsFunc(group, exabgpStep.omitted) {
		return errors.New("the final group must contain an explicit omission")
	}
	for _, step := range group {
		if !step.rawUpdate() {
			return errors.New("the ordered prefix requires a final group of raw UPDATEs")
		}
		if step.allowance != nil && !step.allowance.original.rawUpdate() {
			return errors.New("the ordered prefix requires a raw UPDATE at each release position")
		}
	}
	if last.allowance != nil {
		return errors.New("the terminal UPDATE must be an unchanged positive expectation")
	}
	if !documentableFrame(last.frame) {
		return errors.New("the terminal UPDATE must be an unchanged positive expectation")
	}
	repeated := false
	for _, step := range group[:len(group)-1] {
		if step.allowance != nil && overlapsWireAllowance(step.allowance.original, last) {
			return errors.New("ambiguous terminal UPDATE: the boundary could consume a stale release occurrence")
		}
		if step.allowance == nil && step.sameExpectation(last) {
			repeated = true
		}
	}
	if !repeated {
		return errors.New("the terminal UPDATE must be a repeated positive expectation in the final group")
	}
	// Count after binding: an omission has no Ze observation, and an alternate
	// is the actual observation whose position the declaration names.
	positives := slices.DeleteFunc(slices.Clone(group), exabgpStep.omitted)
	for occurrence := range interleavedPositives {
		if occurrence >= len(positives) {
			return errors.New("the interleaved occurrence must precede the terminal positive")
		}
		independent := positives[occurrence-1]
		for i, step := range positives {
			if i != occurrence-1 && overlapsWireAllowance(step, independent) {
				return errors.New("the interleaved occurrence must be distinguishable from every other positive")
			}
		}
		for _, step := range group {
			if step.allowance != nil && overlapsWireAllowance(step.allowance.original, independent) {
				return errors.New("the interleaved occurrence could consume a stale release value")
			}
		}
	}
	return nil
}

func (s exabgpStep) rawUpdate() bool {
	if s.kind != exabgpStepFrame {
		return false
	}
	if len(s.frame) < bgpHeaderLength {
		return false
	}
	length, err := validateSpeakerHeader(s.frame[:bgpHeaderLength])
	// refuse-by-default: guards validateOrderedPrefix -- false rejects the fixture before either DUT starts.
	if err != nil {
		return false
	}
	if length != len(s.frame) {
		return false
	}
	_, ok := splitUpdateFrame(s.frame)
	return ok
}

func (s exabgpStep) omitted() bool {
	return s.allowance != nil && s.allowance.alternate.kind == exabgpStepUnspecified
}

func (a *exabgpWireAllowance) binding(steps []exabgpStep) (int, error) {
	count := 0
	for i, step := range steps {
		if step.sequence != a.sequence {
			continue
		}
		if a.original.kind == exabgpStepUnspecified {
			if step.kind != a.alternate.kind {
				return 0, errors.New("an extra must belong to an existing group of like expectations")
			}
			if exabgpOpenStep(a.alternate) {
				return 0, errors.New("an extra OPEN cannot be added to a session")
			}
			return i, nil
		}
		if step.sameExpectation(a.original) {
			count++
			if count == a.occurrence {
				return i, nil
			}
		}
	}
	return 0, errors.New("no such release expectation or occurrence in this session and sequence")
}

// overlapsWireAllowance refuses circular substitutions and an addition that
// cancels an omission: a speaker sending the historical group must not satisfy a
// Ze exception through another changed occurrence of the same value.
func overlapsWireAllowance(original, alternate exabgpStep) bool {
	if original.kind == exabgpStepUnspecified {
		return false
	}
	if original.kind != alternate.kind {
		return false
	}
	if original.kind == exabgpStepFrame {
		return bgpFrameEqual(original.frame, alternate.frame)
	}
	return original.sameExpectation(alternate)
}
