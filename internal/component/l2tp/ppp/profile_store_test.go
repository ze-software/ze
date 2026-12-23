// Design: docs/architecture/l2tp/subscriber-session-model.md -- a login's profile and the end of its session
// Related: request.go -- StoreProfile

package ppp

import (
	"errors"
	"testing"
)

// profileStoreLogin starts one session on a real Driver and answers its login
// request, which nothing has answered, with the attempt the transport holds.
func profileStoreLogin(t *testing.T) (*Driver, EventAuthRequest, SessionAttempt) {
	t.Helper()
	driver := NewProductionDriver(discardLogger())
	if err := driver.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Stop)
	start, _, _ := frameLeaseStart(t, 12)
	frameLeaseProxy(&start)
	attempt := start.Attempt
	driver.SessionsIn() <- start
	return driver, readProviderLifetimeAuthRequest(t, driver.AuthEventsOut()), attempt
}

// VALIDATES: while a profile is stored, PPP cannot retire the login's wait and
// the transport cannot cancel its attempt.
// PREVENTS: a session that ends between the check and the store, and leaves a
// profile that nothing clears.
func TestStoreProfileHoldsOffTheEndOfTheSession(t *testing.T) {
	_, request, attempt := profileStoreLogin(t)
	stored := false
	err := request.StoreProfile(func() {
		stored = true
		if request.pending.mu.TryLock() {
			request.pending.mu.Unlock()
			t.Error("PPP can retire the wait during the store")
		}
		if attempt.binding.mu.TryLock() {
			attempt.binding.mu.Unlock()
			t.Error("the transport can cancel the attempt during the store")
		}
	})
	if err != nil {
		t.Fatalf("a login that waits for its answer refused its profile: %v", err)
	}
	if !stored {
		t.Fatal("the profile was not stored")
	}
}

// VALIDATES: a login that no longer waits stores no profile, whichever step
// ended the wait. "attempt canceled" is the instant inside Cancel after the
// attempt is marked and before the worker is signaled.
// PREVENTS: a late Access-Accept that stores a profile under an ID its session
// no longer owns.
func TestStoreProfileRefusesALoginThatNoLongerWaits(t *testing.T) {
	for _, tc := range []struct {
		name string
		end  func(EventAuthRequest, SessionAttempt)
		want error
	}{
		{"wait retired", func(request EventAuthRequest, _ SessionAttempt) {
			request.pending.retire()
		}, ErrRequestExpired},
		{"attempt canceled", func(_ EventAuthRequest, attempt SessionAttempt) {
			attempt.binding.mu.Lock()
			attempt.binding.canceled = true
			attempt.binding.mu.Unlock()
		}, ErrSessionAttemptCanceled},
		{"worker stopped", func(_ EventAuthRequest, attempt SessionAttempt) {
			attempt.Cancel()
		}, ErrRequestExpired},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, request, attempt := profileStoreLogin(t)
			tc.end(request, attempt)
			err := request.StoreProfile(func() { t.Error("the profile was stored") })
			if !errors.Is(err, tc.want) {
				t.Fatalf("StoreProfile = %v, want %v", err, tc.want)
			}
		})
	}

	t.Run("already answered", func(t *testing.T) {
		driver, request, _ := profileStoreLogin(t)
		if err := driver.AuthResponse(request, true, "", nil); err != nil {
			t.Fatal(err)
		}
		// The worker can already have retired the answered wait, which names
		// another error, so only the refusal is fixed.
		if err := request.StoreProfile(func() { t.Error("the profile was stored") }); err == nil {
			t.Fatal("an answered login took another profile")
		}
	})

	t.Run("no session", func(t *testing.T) {
		err := EventAuthRequest{}.StoreProfile(func() { t.Error("the profile was stored") })
		if !errors.Is(err, ErrRequestExpired) {
			t.Fatalf("StoreProfile = %v, want %v", err, ErrRequestExpired)
		}
	})
}
