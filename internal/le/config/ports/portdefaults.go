// Design: docs/architecture/le-tooling.md -- the listener default check
// Detail: exemptions.go -- the leaves that have no default on purpose
// Related: report.go -- what the check answers
// Related: selftest.go -- the check, proved against synthetic schemas
//
// Package configports checks that every ze:listener service of the compiled
// schema gives its endpoint a default the daemon can bind. A service's module
// states them with `refine ip` and `refine port`, and the daemon, ze doctor and
// the editor all read them back from the schema. A refine that is missing, or
// that the compiler lost, leaves an entry that omits the leaf without an
// endpoint, and nothing says so when the module is written.
//
// The check reads the linked schema itself, so it holds no list of services and
// no table of ports.

package configports

import (
	"errors"
	"fmt"
	"net"
	"slices"
	"strconv"

	// Blank import: links every plugin registration and YANG module, so the
	// schema below is the one the daemon reads.
	_ "github.com/ze-software/ze/internal/component/plugin/all"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/textbuf"
	leaction "github.com/ze-software/ze/internal/le/le/action"
)

// The two leaves of a listener endpoint, by their YANG names.
const (
	leafIP   = "ip"
	leafPort = "port"
)

// noPort is the yang-port of a row whose schema states no numeric port.
const noPort = -1

// schemaReader answers the schema a check judges. The tests and the selftest
// supply one of their own.
type schemaReader func() (*config.Schema, error)

// Check judges every ze:listener service of the schema read answers.
//
// The error says the check had nothing to judge: the schema could not be read,
// or it declares no listener service at all.
func Check(read schemaReader, exemptions []exemption) (Result, error) {
	schema, err := read()
	if err != nil {
		return Result{}, fmt.Errorf("read the YANG schema: %w", err)
	}
	services := config.DiscoverListenerServices(schema)
	if len(services) == 0 {
		return Result{}, errors.New("the YANG schema declares no ze:listener service, so no default was checked; " +
			"run the check through ./le, which links every shipped module")
	}

	var drifts []Drift
	used := make(map[int]bool, len(exemptions))
	for _, service := range services {
		for _, leaf := range []string{leafIP, leafPort} {
			drift, usable := judge(service, leaf)
			if usable {
				continue
			}
			if drift.Reason == ReasonNoDefault {
				if i := excusing(exemptions, service.Name, leaf); i >= 0 {
					used[i] = true
					continue
				}
			}
			drifts = append(drifts, drift)
		}
	}
	drifts = append(drifts, refusedExemptions(exemptions, used)...)
	return Result{Drifts: drifts, Checked: len(services), Valid: len(drifts) == 0}, nil
}

// judge answers true when the schema default of one endpoint leaf can be bound,
// and otherwise the finding. "Can be bound" is what defaultListenerEndpoint
// (internal/component/config/listener.go) accepts, so a service that passes has
// a default endpoint ze doctor can probe. Port 0 is refused with the rest: the
// kernel would pick a port no client and no probe can know.
func judge(service config.ListenerService, leaf string) (Drift, bool) {
	value := service.DefaultIP
	usable := net.ParseIP(value) != nil
	wanted := "an IP address"
	if leaf == leafPort {
		value = service.DefaultPort
		usable = portNumber(value) > 0
		wanted = "a port from 1 to 65535"
	}
	if usable {
		return Drift{}, true
	}

	drift := Drift{
		Service: service.Name, Leaf: leaf,
		Path:   config.JoinPath(slices.Concat(service.Containers, []string{service.ListName})...),
		YANGIP: service.DefaultIP, YANGPort: portNumber(service.DefaultPort),
	}
	var tb textbuf.Buffer
	if value == "" {
		drift.Reason = ReasonNoDefault
		drift.Detail = tb.Str("the schema gives the ").Str(leaf).Str(" leaf no default, so an entry that omits it has no endpoint; ").
			Str("add `refine ").Str(leaf).Str("` to the list's `uses zt:listener`, or a reasoned exemption to ").Str(exemptionsFile).String()
		return drift, false
	}
	drift.Reason = ReasonInvalidEndpoint
	drift.Detail = tb.Str("the ").Str(leaf).Str(" default \"").Str(value).Str("\" is not ").Str(wanted).
		Str(", so an entry that omits the leaf cannot bind; correct `refine ").Str(leaf).Str("` in the module that declares the list").String()
	return drift, false
}

// portNumber answers a schema default as a port, or noPort when it is not one.
func portNumber(value string) int {
	port, err := strconv.ParseUint(value, 10, 16)
	if err != nil {
		return noPort
	}
	return int(port)
}

// runCheck is the `check` action over the schema this binary links.
func runCheck() (any, int) { return answerCheck(config.YANGSchema, shippedExemptions) }

// answerCheck answers 1 for a schema that holds a finding and 2 for one the
// check could not judge, which is a different fact.
func answerCheck(read schemaReader, exemptions []exemption) (any, int) {
	result, err := Check(read, exemptions)
	if err != nil {
		leaction.ReportError(err)
		return nil, 2
	}
	if !result.Valid {
		return result, 1
	}
	return result, 0
}
