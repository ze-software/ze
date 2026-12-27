// Design: docs/guide/ospf.md -- adjacency, BFD, database and route evidence from one live daemon
// Related: demos/terminal/topics/ospf -- a silent neighbor found by BFD, and its recovery

package siteterminaldemo

import (
	"fmt"
	"strings"
	"time"
)

const (
	ospfBFDDownMetric = "ze_ospf_bfd_session_down_total"
	ospfBFDDowns      = "show metrics label interface frr0 | limit name " + ospfBFDDownMetric
	// ospfDeadInterval is how long OSPF alone trusts a silent neighbor.
	ospfDeadInterval = 40 * time.Second
)

type networkOSPFDatabase struct {
	Areas []struct {
		// AreaID is a four-octet array in the LSDB producer's JSON, not
		// the dotted-quad string used by neighbor and interface views.
		Area *[4]byte `json:"area"`
		LSAs []struct {
			Type              string `json:"type"`
			AdvertisingRouter string `json:"advertising-router"`
		} `json:"lsas"`
	} `json:"areas"`
}

func networkHasFRRRouterLSA(database networkOSPFDatabase) bool {
	for _, area := range database.Areas {
		if area.Area == nil || *area.Area != [4]byte{} {
			continue
		}
		for _, lsa := range area.LSAs {
			if lsa.Type == "router" && lsa.AdvertisingRouter == showcaseFRRRouterID {
				return true
			}
		}
	}
	return false
}

func observeTopicOSPF(stage string) error {
	if stage == stageAbsent {
		if err := requireLiveTopicAbsent(demoOSPFAdjacency); err != nil {
			return err
		}
		answer, err := showcaseCLI("show ospf neighbor | json | no-more")
		if err != nil && strings.Contains(answer+err.Error(), "is not available: ") {
			return nil
		}
		if err != nil {
			return err
		}
		if strings.TrimSpace(answer) == "[]" || strings.TrimSpace(answer) == jsonNull {
			return nil
		}
		return fmt.Errorf("OSPF neighbors exist before live commit: %s", answer)
	}
	if stage != stageHealthy && stage != stageFailed {
		return fmt.Errorf("unknown OSPF stage %q", stage)
	}
	neighbors, err := networkJSON[[]struct {
		Interface string `json:"interface"`
		RouterID  string `json:"router-id"`
		State     string `json:"state"`
		Address   string `json:"address"`
		BFD       string `json:"bfd"`
	}]("show ospf neighbor")
	if err != nil {
		return err
	}
	full, bfd := false, false
	for _, neighbor := range neighbors {
		if neighbor.Interface == showcaseFRRLink && neighbor.RouterID == showcaseFRRRouterID && neighbor.Address == showcaseFRRPeerAddress && neighbor.State == "full" {
			full, bfd = true, neighbor.BFD == "up"
		}
	}
	// show rib ospf answers one row per primary next hop of each OSPF route.
	routes, err := networkJSON[struct {
		Routes []struct {
			Prefix    string `json:"prefix"`
			Protocol  string `json:"protocol"`
			NextHop   string `json:"next-hop"`
			Interface string `json:"interface"`
		} `json:"routes"`
	}]("show rib ospf")
	if err != nil {
		return err
	}
	route := false
	for _, row := range routes.Routes {
		if row.Prefix == "10.255.1.2/32" && row.Protocol == "ospf" && row.NextHop == showcaseFRRPeerAddress && row.Interface == showcaseFRRLink {
			route = true
		}
	}
	interfaces, err := networkJSON[[]struct {
		Name  string `json:"name"`
		Hello uint32 `json:"hello-interval"`
		Dead  uint32 `json:"dead-interval"`
	}]("show ospf interface | recursive")
	if err != nil {
		return err
	}
	timers := false
	for _, iface := range interfaces {
		if iface.Name == showcaseFRRLink && iface.Hello == 10 && iface.Dead == 40 {
			timers = true
		}
	}
	if stage == stageFailed {
		downs, err := networkMetric(ospfBFDDowns)
		if err != nil {
			return err
		}
		if timers && !full && !route && downs > 0 {
			return nil
		}
		return fmt.Errorf("OSPF failed: timers=%t Full=%t loopback-route=%t neighbors declared down by BFD=%g", timers, full, route, downs)
	}
	database, err := networkJSON[networkOSPFDatabase]("show ospf database | limit type router")
	if err != nil {
		return err
	}
	routerLSA := networkHasFRRRouterLSA(database)
	if full && bfd && route && timers && routerLSA {
		return nil
	}
	return fmt.Errorf("OSPF healthy: Full=%t BFD up=%t FRR Router-LSA=%t loopback-route=%t matching-timers=%t", full, bfd, routerLSA, route, timers)
}

// ospfBFDDownCount reads how many neighbors BFD has declared down. Ze publishes
// the counter with the first one, so its name is unknown until then, and that
// answer alone means zero.
func ospfBFDDownCount() (float64, error) {
	count, err := networkMetric(ospfBFDDowns)
	if err != nil && namesNothingYet(err, `show metrics holds no name "`+ospfBFDDownMetric+`"`) {
		return 0, nil
	}
	return count, err
}

func awaitTopicOSPF(stage string) error {
	return awaitNetworkObservation("OSPF "+stage, 80*time.Second, func() error { return observeTopicOSPF(stage) })
}

func checkTopicOSPF() error {
	pid, err := showcasePID()
	if err != nil {
		return err
	}
	if err := observeTopicOSPF(stageAbsent); err != nil {
		return err
	}
	if err := loadShowcaseSections("topics/ospf/1-area.conf", "topics/ospf/2-interface.conf", "topics/ospf/3-bfd.conf"); err != nil {
		return err
	}
	if err := awaitTopicOSPF(stageHealthy); err != nil {
		return err
	}
	baseline, err := ospfBFDDownCount()
	if err != nil {
		return err
	}
	if err := requireShowcasePID(pid); err != nil {
		return err
	}
	cut := time.Now()
	if err := controlNetworkFixture(showcaseFRR, controlSilence); err != nil {
		return err
	}
	if err := awaitTopicOSPF(stageFailed); err != nil {
		return err
	}
	// Hellos are 10 seconds apart, so the dead timer cannot fire sooner than
	// 30 seconds after the cut. Eight leave room for the commands that look.
	if elapsed := time.Since(cut); elapsed > 8*time.Second {
		return fmt.Errorf("the silent neighbor was lost after %s: BFD has to be far faster than the %s dead interval", elapsed, ospfDeadInterval)
	}
	downs, err := networkMetric(ospfBFDDowns)
	if err != nil {
		return err
	}
	if downs <= baseline {
		return fmt.Errorf("BFD did not declare the silent neighbor down: %g <= %g", downs, baseline)
	}
	if err := requireShowcasePID(pid); err != nil {
		return err
	}
	if err := controlNetworkFixture(showcaseFRR, controlAnswer); err != nil {
		return err
	}
	if err := awaitTopicOSPF(stageHealthy); err != nil {
		return err
	}
	return requireShowcasePID(pid)
}
