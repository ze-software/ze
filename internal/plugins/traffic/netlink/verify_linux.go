// Design: docs/guide/traffic-control.md -- kernel traffic control rate admission before kernel mutation

//go:build linux

package trafficnetlink

import (
	"fmt"

	"github.com/ze-software/ze/internal/component/traffic"
)

// verifyDesired runs at config verification and at Apply for dynamic subscriber
// callers. Invalid rates or classless/classful mixtures must not replace a live
// root and then fail before its upload policer is installed.
func verifyDesired(desired map[string]traffic.InterfaceQoS) error {
	for _, name := range sortedDesiredNames(desired) {
		qos := desired[name]
		if qos.Qdisc.Type == 0 {
			if !qos.Egress.Set() {
				if !qos.Ingress.Set() {
					return fmt.Errorf("interface %q: QoS configuration has neither root qdisc, egress policer, nor ingress policer", name)
				}
			}
		}
		if qos.Qdisc.Type != 0 {
			if qos.Egress.Set() {
				return fmt.Errorf("interface %q: root qdisc and egress policer are mutually exclusive", name)
			}
		}
		if qos.Egress.Set() {
			if _, err := egressPolicerFilter(qos.Egress, 0); err != nil {
				return fmt.Errorf("interface %q: %w", name, err)
			}
		} else if qos.Qdisc.Type != 0 {
			if _, err := translateQdisc(qos.Qdisc, 0); err != nil {
				return fmt.Errorf("interface %q: %w", name, err)
			}
			for i, class := range qos.Qdisc.Classes {
				if _, err := translateClass(qos.Qdisc.Type, class, 0, tcHandle(0), uint32(i+1)); err != nil {
					return fmt.Errorf("interface %q class %q: %w", name, class.Name, err)
				}
			}
		}
		if qos.Ingress.Set() {
			if _, err := ingressPolicerFilter(qos.Ingress, 0); err != nil {
				return fmt.Errorf("interface %q: %w", name, err)
			}
		}
	}
	return nil
}
