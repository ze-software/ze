package fixture

import (
	"strings"
	"testing"
)

// listingPage is a part of a scrape: the link of uplink is unreadable, and its bond has
// two members.
const listingPage = `ze_interface_members{about="bond",interface="uplink",member="active"} 2
ze_interface_members{about="bond",interface="uplink",member="configured"} 2
ze_interface_state{about="link",interface="lan0",state="up"} 1
ze_interface_state{about="link",interface="uplink",state="unreadable"} 1
ze_interface_state{about="link",interface="uplink",state="up"} 0
ze_interface_events_total{about="link",interface="lan0",result="coalesced"} 3
`

// VALIDATES: listingStatesHold accepts a subject that has the wanted state alone, and
// refuses another state, a second one at 1, and a subject that is not in the page.
//
// PREVENTS: a functional test of a failed listing that passes on a page without the
// interface, or while two states hold.
//
// MUTATION: drop the check of the total in listingStatesHold, and two states pass.
func TestListingStatesHold(t *testing.T) {
	unreadable := []listedState{{listingLink, listingUplink, listingUnreadable}}
	if err := listingStatesHold(listingPage, unreadable); err != nil {
		t.Errorf("the state that holds was refused: %v", err)
	}
	both := strings.Replace(listingPage, `interface="uplink",state="up"} 0`, `interface="uplink",state="up"} 1`, 1)
	refused := map[string]struct {
		page string
		want listedState
	}{
		"another state":   {listingPage, listedState{listingLink, listingUplink, "up"}},
		"two states":      {both, unreadable[0]},
		"another subject": {listingPage, listedState{listingTraffic, listingUplink, listingUnreadable}},
		"no such object":  {listingPage, listedState{listingLink, listingWan, listingUnreadable}},
	}
	for name, c := range refused {
		if err := listingStatesHold(c.page, []listedState{c.want}); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

// VALIDATES: listingKept takes the numbers of wan0 and uplink and no state, and refuses a
// page where one of them changed.
//
// PREVENTS: a comparison that is always equal because it reads no line.
//
// MUTATION: return nil from listingNumbers, and the change is accepted.
func TestListingNumbersAreTheNumbersAlone(t *testing.T) {
	if got := listingNumbers(listingPage); len(got) != 2 {
		t.Errorf("listingNumbers = %q, want the two members of uplink", got)
	}
	changed := strings.Replace(listingPage, `member="active"} 2`, `member="active"} 0`, 1)
	if got, want := listingNumbers(changed), listingNumbers(listingPage); strings.Join(got, "\n") == strings.Join(want, "\n") {
		t.Error("a number that went to 0 looks like the one of before")
	}
}
