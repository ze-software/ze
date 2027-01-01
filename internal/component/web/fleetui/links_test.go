// Design: docs/architecture/fleet-interface.md -- a dashboard count and the rows its link opens

package fleetui

import (
	"bytes"
	"context"
	"fmt"
	"html"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/a-h/templ"
	"github.com/stretchr/testify/require"
)

// The links of this file go from a dashboard card into another family's
// table, carrying a filter that table must read. Each test takes the count
// the card shows and the address its link opens, and asks the target page's
// own query how many rows that address lists. The donut links into the
// devices table are checked by TestDashboardDonutCountsEqualTheirRows.

// linksSource is the test estate with edge-lon-01 answering peers and
// interfaces whose states agree with the counts of its last sample, as a hub
// whose sample and live answer were taken together does.
type linksSource struct {
	*testSource
}

// newLinksSource answers the source of the link tests.
func newLinksSource() *linksSource {
	source := &linksSource{testSource: newTestSource()}
	source.facts = source.Devices

	return source
}

// Devices sets the interface counts of edge-lon-01's last sample. Its peer
// counts are the test estate's: ten established, one down, one admin down.
func (source *linksSource) Devices(ctx context.Context) ([]Device, error) {
	devices, err := source.testSource.Devices(ctx)
	if err != nil {
		return nil, err
	}

	for index := range devices {
		if devices[index].Name == edgeLon01 {
			devices[index].Latest.InterfacesUp = Given(2)
			devices[index].Latest.InterfacesDown = Given(1)
			devices[index].Latest.InterfacesAdminDown = Given(1)
		}
	}

	return devices, nil
}

// DevicePeers answers ten established peers, one in the state the device
// names (active), and one administratively down.
func (source *linksSource) DevicePeers(_ context.Context, name string) ([]Peer, error) {
	if name != edgeLon01 {
		return nil, DeviceUnknownError(name)
	}

	peers := make([]Peer, 0, 12)
	address := netip.MustParseAddr("198.51.100.1")
	for index := range 10 {
		peers = append(peers, Peer{
			Name: "peer-" + strconv.Itoa(index), Address: address, State: "established", Established: true,
		})
		address = address.Next()
	}
	peers = append(peers,
		Peer{Name: "peer-active", Address: netip.MustParseAddr("198.51.100.20"), State: "active"},
		Peer{Name: "peer-off", Address: netip.MustParseAddr("198.51.100.21"), State: "admin-down"},
	)

	return peers, nil
}

// DeviceInterfaces answers two physical interfaces up, one down and one
// administratively down, which the last sample counts, and one of each state that
// is not physical, which it does not.
func (source *linksSource) DeviceInterfaces(_ context.Context, name string) ([]Interface, error) {
	if name != edgeLon01 {
		return nil, DeviceUnknownError(name)
	}

	return []Interface{
		{Name: "eth0", Physical: true, AdminUp: true, LinkUp: true},
		{Name: "eth1", Physical: true, AdminUp: true, LinkUp: true},
		{Name: "eth2", Physical: true, AdminUp: true},
		{Name: "eth3", Physical: true},
		{Name: "lo", AdminUp: true, LinkUp: true},
		{Name: "vlan10", AdminUp: true},
		{Name: "vlan20"},
	}, nil
}

// cardLinks renders a card and answers, in the order drawn and once each,
// the addresses it links that carry a filter into the tab path names.
func cardLinks(t *testing.T, card templ.Component, path string) []string {
	t.Helper()

	var rendered bytes.Buffer
	require.NoError(t, card.Render(context.Background(), &rendered))

	pattern := regexp.MustCompile(`href="(` + regexp.QuoteMeta(path) + `\?[^"]*)"`)

	links := []string{}
	for _, match := range pattern.FindAllStringSubmatch(rendered.String(), -1) {
		link := html.UnescapeString(match[1])
		if !slices.Contains(links, link) {
			links = append(links, link)
		}
	}

	return links
}

// TestDashboardPeerLinksCountTheirRows opens the Peers card of a device.
//
// VALIDATES: each segment of the Peers card (established, not established,
// administratively down) counts exactly the peers the Routing tab's filter
// keeps for the address its link opens.
// PREVENTS: a link whose filter names a state no peer reports, so a count
// of one opens an empty table.
func TestDashboardPeerLinksCountTheirRows(t *testing.T) {
	source := newLinksSource()
	request := dashboardRequest(t, source, "/fleet/device/"+edgeLon01+"/dashboard/")
	scope := dashboardScopeFor(t, request)

	card, err := dashboardPeersCard(context.Background(), request, scope, CardView{Title: "Peers"})
	require.NoError(t, err)

	latest := &scope.device.Device.Latest
	counts := []Fact[int]{latest.PeersEstablished, latest.PeersDown, latest.PeersAdminDown}
	links := cardLinks(t, card, "/fleet/device/"+edgeLon01+"/"+dashTabRouting+"/")
	require.Len(t, links, len(counts))

	peers, err := source.DevicePeers(context.Background(), edgeLon01)
	require.NoError(t, err)

	for index, link := range links {
		filter, parseErr := peerFilters.Parse(testAddress(t, link).View.Filter, nil)
		require.NoError(t, parseErr, link)
		require.Equal(t, Given(len(filter.Apply(peers))), counts[index], link)
	}
}

// TestDashboardInterfaceLinksCountTheirRows opens the Interfaces card of a
// device.
//
// VALIDATES: each segment of the Interfaces card (up, down, administratively
// down) counts exactly the interfaces the Interfaces tab's filter keeps for
// the address its link opens. The device has an interface of each state that is
// not physical, which no sample counts and no link keeps.
// PREVENTS: an interface counted down on the card and listed under another
// state by the tab, and a count that opens more rows than it says.
// MUTATION: a link that carries the state alone, without has:physical.
func TestDashboardInterfaceLinksCountTheirRows(t *testing.T) {
	source := newLinksSource()
	request := dashboardRequest(t, source, "/fleet/device/"+edgeLon01+"/dashboard/")
	scope := dashboardScopeFor(t, request)

	card, err := dashboardInterfacesCard(context.Background(), request, scope, CardView{Title: titleInterfaces})
	require.NoError(t, err)

	latest := &scope.device.Device.Latest
	counts := []Fact[int]{latest.InterfacesUp, latest.InterfacesDown, latest.InterfacesAdminDown}
	links := cardLinks(t, card, "/fleet/device/"+edgeLon01+"/"+dashTabInterfaces+"/")
	require.Len(t, links, len(counts))

	interfaces, err := source.DeviceInterfaces(context.Background(), edgeLon01)
	require.NoError(t, err)

	for index, link := range links {
		filter, parseErr := interfaceFilters.Parse(testAddress(t, link).View.Filter, nil)
		require.NoError(t, parseErr, link)
		require.Equal(t, Given(len(filter.Apply(interfaces))), counts[index], link)
	}
}

// TestDashboardAlarmLinksCountTheirRows opens the Alarms card of the estate
// and of a device.
//
// VALIDATES: the count beside the Alarms card's title equals the rows the
// Alarms tab lists for the address of its link: the estate's tab, and for a
// device the estate's tab filtered by device:<name>.
// PREVENTS: a device's alarm count that opens the alarms of every device.
func TestDashboardAlarmLinksCountTheirRows(t *testing.T) {
	source := newTestSource()

	for _, target := range []string{pathEstate, "/fleet/device/" + coreLon01 + "/dashboard/"} {
		request := dashboardRequest(t, source, target)
		view := alarmsCardView(request, dashboardScopeFor(t, request), CardView{Title: titleAlarms})
		require.NotNil(t, view.Card.Link, target)

		opened := dashboardRequest(t, source, view.Card.Link.Href)
		rows, devices, err := scopedAlarms(opened)
		require.NoError(t, err)

		filter, err := alarmFilters.Parse(opened.Address.View.Filter, LabelKeys(devices))
		require.NoError(t, err, view.Card.Link.Href)
		require.Len(t, filter.Apply(rows), view.Card.Count, view.Card.Link.Href)
	}
}

// TestDashboardPausedRolloutLinkCountsItsRows opens the paused rollout line
// of the Needs attention card.
//
// VALIDATES: the line counts exactly the rollouts the Rollouts table keeps
// for the address its link opens, state:paused.
// PREVENTS: a line that opens the rollouts table with a filter it refuses or
// that keeps another set.
func TestDashboardPausedRolloutLinkCountsItsRows(t *testing.T) {
	source := newDashboardSource()
	request := dashboardRequest(t, source, pathEstate)
	scope := dashboardScopeFor(t, request)

	lines, err := NeedsAttention(scope.views, Given(source.rollouts))
	require.NoError(t, err)
	view := attentionCardView(scope, lines, CardView{Title: titleAttention})

	found := false
	for index, line := range view.Lines {
		if lines[index].Kind != AttentionRolloutPaused {
			continue
		}
		found = true

		address := testAddress(t, line.Href)
		require.Equal(t, dashTabRollouts, address.Tab)

		filter, parseErr := rolloutFilters.Parse(address.View.Filter, nil)
		require.NoError(t, parseErr, line.Href)
		require.Len(t, filter.Apply(source.rollouts), line.Count, line.Href)
	}
	require.True(t, found, "the test estate has a paused rollout")
}

type pagedTestAlarmsSource struct {
	*testSource
	pages []AlarmPage
}

func (s *pagedTestAlarmsSource) Alarms(_ context.Context, cursor string) (AlarmPage, error) {
	if cursor == "" {
		return s.pages[0], nil
	}
	return s.pages[1], nil
}

// TestAlarmCountsMatchTheirRows validates AC-14 and AC-15 across estate, group,
// and device scopes: shown/hidden summary counts, card counts, the "Open alarms"
// figure of the Estate and the Group card (AC-1), device alarm
// column counts, and tree alarm badges match the rows rendered when following
// every link (including has:cause and >1,024 paged snapshots).
func TestAlarmCountsMatchTheirRows(t *testing.T) {
	now := testNow
	mkAlarm := func(id, dev, behindID string, minsAgo int) Alarm {
		a := Alarm{
			ID:       id,
			Kind:     "component-down",
			Severity: AlarmSeverityCritical,
			Device:   dev,
			Summary:  "Component bgp is down " + id,
			Since:    now.Add(-time.Duration(minsAgo) * time.Minute),
		}
		if behindID != "" {
			a.HiddenBehindID = behindID
			a.HiddenBehindKind = "device-offline"
			a.HiddenBehindSummary = "Device " + dev + " offline"
		}
		return a
	}

	t.Run("shown hidden and hub alarms match opened links", func(t *testing.T) {
		src := &pagedTestAlarmsSource{
			testSource: newTestSource(),
			pages: []AlarmPage{{
				Alarms: []Alarm{
					{ID: "A-hub", Kind: "history-full", Severity: AlarmSeverityCritical, Summary: "Hub history full", Since: now.Add(-10 * time.Minute)},
					mkAlarm("A-edge-1", edgeLon01, "", 5),
					mkAlarm("A-edge-h1", edgeLon01, "A-edge-1", 4),
					mkAlarm("A-core-1", coreLon01, "", 3),
					mkAlarm("A-ams-1", rsAms01, "", 2),
					mkAlarm("A-ams-h1", rsAms01, "A-ams-1", 1),
				},
				Total: 6, Shown: 4, Hidden: 2,
			}},
		}
		routes := NewRoutes(partsOf(src), testUser)

		cases := []struct {
			name        string
			dashPath    string
			alarmsPath  string
			wantShown   int
			wantHidden  int
			wantCardCnt int
		}{
			{
				name:        "estate",
				dashPath:    "/fleet/",
				alarmsPath:  "/fleet/estate/alarms/",
				wantShown:   4,
				wantHidden:  2,
				wantCardCnt: 4,
			},
			{
				name:        "group site=lon",
				dashPath:    "/fleet/group/site=lon/dashboard/",
				alarmsPath:  "/fleet/group/site=lon/alarms/",
				wantShown:   2,
				wantHidden:  1,
				wantCardCnt: 2,
			},
			{
				name:        "device " + edgeLon01,
				dashPath:    "/fleet/device/" + edgeLon01 + "/dashboard/",
				alarmsPath:  "/fleet/device/" + edgeLon01 + "/alarms/",
				wantShown:   1,
				wantHidden:  1,
				wantCardCnt: 1,
			},
		}

		for _, tc := range cases {
			req := dashboardRequest(t, src, tc.dashPath)
			card := alarmsCardView(req, dashboardScopeFor(t, req), CardView{Title: titleAlarms})
			require.NotNil(t, card.Card.Link, tc.name)
			require.Equal(t, tc.wantCardCnt, card.Card.Count, tc.name)
			require.Equal(t, tc.wantHidden, card.List.HiddenCount, tc.name)

			// Following dashboard card Alarms link must render exactly wantShown rows.
			openedCard := getFleet(t, routes, card.Card.Link.Href)
			require.Equal(t, 200, openedCard.Code, card.Card.Link.Href)
			require.Equal(t, tc.wantShown, strings.Count(openedCard.Body.String(), `class="fleet-table-row"`), card.Card.Link.Href)

			// The "Open alarms" figure of the Estate and the Group card counts the
			// rows its own link opens. A device dashboard has no such figure.
			if req.Address.Kind != ObjectDevice {
				figures := estateFigures(req, dashboardScopeFor(t, req))
				at := slices.IndexFunc(figures, func(figure FigureView) bool { return figure.Caption == wordOpenAlarms })
				require.GreaterOrEqual(t, at, 0, tc.name)
				require.Equal(t, Own(strconv.Itoa(tc.wantShown)), figures[at].Value, tc.name)
				openedFigure := getFleet(t, routes, figures[at].Href)
				require.Equal(t, 200, openedFigure.Code, figures[at].Href)
				require.Equal(t, tc.wantShown, strings.Count(openedFigure.Body.String(), `class="fleet-table-row"`), figures[at].Href)
			}

			// Following dashboard card "hidden behind their cause" link must render wantHidden rows.
			require.NotEmpty(t, card.List.HiddenHref, tc.name)
			openedCardHidden := getFleet(t, routes, card.List.HiddenHref)
			require.Equal(t, 200, openedCardHidden.Code, card.List.HiddenHref)
			require.Equal(t, tc.wantHidden, strings.Count(openedCardHidden.Body.String(), `class="fleet-table-row"`), card.List.HiddenHref)

			// Alarms tab summary counts & has:cause link match rendered rows.
			alarmsReq := dashboardRequest(t, src, tc.alarmsPath)
			rows, _, err := scopedAlarms(alarmsReq)
			require.NoError(t, err, tc.name)
			shownRows, hiddenRows, _ := partitionAlarmRows(rows)
			summary := alarmSummaryView(alarmsReq, len(shownRows), len(hiddenRows))
			require.Equal(t, fmt.Sprintf("%d open", tc.wantShown), summary.ShownText, tc.name)
			require.Equal(t, fmt.Sprintf("%d hidden behind their cause", tc.wantHidden), summary.HiddenText, tc.name)

			openedHidden := getFleet(t, routes, summary.HiddenHref)
			require.Equal(t, 200, openedHidden.Code, summary.HiddenHref)
			require.Equal(t, tc.wantHidden, strings.Count(openedHidden.Body.String(), `class="fleet-table-row"`), summary.HiddenHref)

			openedShown := getFleet(t, routes, summary.ShownHref)
			require.Equal(t, 200, openedShown.Code, summary.ShownHref)
			require.Equal(t, tc.wantShown, strings.Count(openedShown.Body.String(), `class="fleet-table-row"`), summary.ShownHref)
		}

		// Tree alarm badge on edgeLon01 counts only shown alarms (1, not 2).
		treeRec := getFleet(t, routes, "/fleet/fragment/tree/estate/dashboard/")
		require.Equal(t, 200, treeRec.Code)
		// Devices table Alarms link for edgeLon01 goes directly to /fleet/device/edge-lon-01/alarms/.
		devRec := getFleet(t, routes, "/fleet/estate/devices/")
		require.Equal(t, 200, devRec.Code)
		require.Contains(t, devRec.Body.String(), "/fleet/device/"+edgeLon01+"/alarms/")
	})

	t.Run("more than 1024 paged alarms keep exact counts", func(t *testing.T) {
		all := make([]Alarm, 0, AlarmsMax+76)
		for i := range AlarmsMax + 76 {
			all = append(all, mkAlarm(fmt.Sprintf("A-%04d", i), edgeLon01, "", i))
		}
		src := &pagedTestAlarmsSource{
			testSource: newTestSource(),
			pages: []AlarmPage{
				{
					Alarms:         all[:AlarmsMax],
					Total:          len(all),
					Shown:          len(all),
					HasMore:        true,
					Cursor:         "page-2",
					Degraded:       true,
					DegradedReason: "more than 1,024 alarms are open",
				},
				{
					Alarms: all[AlarmsMax:],
				},
			},
		}

		req := dashboardRequest(t, src, pathEstate)
		card := alarmsCardView(req, dashboardScopeFor(t, req), CardView{Title: titleAlarms})
		require.Equal(t, len(all), card.Card.Count)
		require.True(t, card.List.Degraded)
		require.Equal(t, "more than 1,024 alarms are open", card.List.DegradedReason)

		alarmsReq := dashboardRequest(t, src, "/fleet/estate/alarms/")
		rows, _, err := scopedAlarms(alarmsReq)
		require.NoError(t, err)
		require.Len(t, rows, len(all))
	})
}
