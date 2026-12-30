// Design: docs/architecture/l2tp/bng-5-pppoe.md -- synchronous local PPPoE policer rate transactions
// Related: subsystem.go -- hosts rateMu and lifetime cleanup
// Related: dataplane/vpp/rate_policy.go -- per-session VPP policer controller

package pppoe

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/component/l2tp/subscriber"
	coreshaper "github.com/ze-software/ze/internal/core/shaper"
)

const (
	pppoeRateTransactionLifetime = time.Minute
	pppoeRateTokenKey            = "token"
)

type pppoeRateRequest struct {
	SubscriberID string `json:"subscriber-id,omitempty"`
	Operation    string `json:"operation"`
	Token        string `json:"token,omitempty"`
	TunnelID     uint16 `json:"tunnel-id,omitempty"`
	SessionID    uint16 `json:"session-id,omitempty"`
	Interface    string `json:"interface,omitempty"`
	Mode         string `json:"mode,omitempty"`
	DownloadRate uint64 `json:"download-rate,omitempty"`
	UploadRate   uint64 `json:"upload-rate,omitempty"`
}

type pppoeRateChange interface {
	transaction() *pppoeRateTransaction
}

type pppoeRateTransaction struct {
	request pppoeRateRequest
	token   string
	peer    netip.Addr
	server  *InterfaceServer
	session *Session
	localTx subscriber.RateTransaction
	rates   subscriber.Rates
	expires time.Time
}

func (tx *pppoeRateTransaction) transaction() *pppoeRateTransaction { return tx }

type pppoeAppliedRate struct{ *pppoeRateTransaction }
type pppoeCommittedRate struct{ *pppoeRateTransaction }
type pppoeRolledBackRate struct{ *pppoeRateTransaction }

// ExecuteRateTransaction runs one synchronous subscriber rate transaction for a
// session backed by a local rate policy (such as VPP per-session policers).
func (s *Subsystem) ExecuteRateTransaction(args []string, peer string) (any, error) {
	if len(args) != 2 {
		return nil, errors.New("rate transaction requires the transaction keyword and one JSON value")
	}
	if args[0] != "transaction" {
		return nil, errors.New("rate transaction requires the transaction keyword")
	}
	if len(args[1]) > 8192 {
		return nil, errors.New("rate transaction exceeds 8192 bytes")
	}
	if peer == "" {
		return nil, errors.New("rate transaction has no authenticated source peer")
	}
	source, err := netip.ParseAddr(peer)
	if err != nil {
		return nil, fmt.Errorf("invalid authorization source address: %w", err)
	}
	var request pppoeRateRequest
	decoder := json.NewDecoder(strings.NewReader(args[1]))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil {
		return nil, err
	}
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		return nil, errors.New("rate transaction must contain exactly one JSON object")
	}
	if request.Operation == "prepare" {
		if request.Token != "" {
			return nil, errors.New("prepare must not carry an existing transaction token")
		}
	} else {
		followup := pppoeRateRequest{Operation: request.Operation, Token: request.Token}
		if request != followup {
			return nil, errors.New("only prepare may carry subscriber identity and rates")
		}
	}

	s.rateMu.Lock()
	defer s.rateMu.Unlock()

	operations := map[string]func(pppoeRateRequest, netip.Addr) (any, error){
		"prepare":  s.prepareRateLocked,
		"apply":    s.applyRateLocked,
		"rollback": s.rollbackRateLocked,
		"commit":   s.commitRateLocked,
	}
	op, found := operations[request.Operation]
	if !found {
		return nil, fmt.Errorf("unknown rate transaction operation %q", request.Operation)
	}
	if s.ratePending != nil && !s.rateTime().Before(s.ratePending.transaction().expires) {
		if _, err := s.restoreRateLocked(s.ratePending); err != nil && s.ratePending != nil {
			return nil, fmt.Errorf("recover expired rate transaction: %w", err)
		}
	}
	return op(request, source.Unmap())
}

func (s *Subsystem) rateTime() time.Time {
	if s.rateNow != nil {
		return s.rateNow()
	}
	return time.Now()
}

func (s *Subsystem) clearPendingRateTransactions() {
	s.rateMu.Lock()
	defer s.rateMu.Unlock()
	s.ratePending, s.rateLast = nil, nil
}

func (s *Subsystem) invalidateRateSession(subscriberID string) {
	if subscriberID == "" {
		return
	}
	s.rateMu.Lock()
	defer s.rateMu.Unlock()
	if s.ratePending != nil && s.ratePending.transaction().request.SubscriberID == subscriberID {
		s.ratePending = nil
	}
	if s.rateLast != nil && s.rateLast.transaction().request.SubscriberID == subscriberID {
		s.rateLast = nil
	}
}

func (s *Subsystem) clearTransactionIfLocked(tx *pppoeRateTransaction) {
	if s.ratePending != nil && s.ratePending.transaction() == tx {
		s.ratePending = nil
	}
	if s.rateLast != nil && s.rateLast.transaction() == tx {
		s.rateLast = nil
	}
}

func (s *Subsystem) sessionDepartedForTx(tx *pppoeRateTransaction) bool {
	if tx == nil {
		return true
	}
	if tx.server == nil {
		return true
	}
	if tx.server.sessions.admittedBySubscriberID(tx.request.SubscriberID) == nil {
		return true
	}
	return tx.server.sessions.ratePolicyFor(tx.session) == nil
}

func (s *Subsystem) sessionBySubscriberID(id string) (*InterfaceServer, *Session, subscriber.LocalRatePolicy, error) {
	s.mu.Lock()
	servers := make([]*InterfaceServer, 0, len(s.servers))
	for _, srv := range s.servers {
		servers = append(servers, srv)
	}
	s.mu.Unlock()

	for _, srv := range servers {
		sess := srv.sessions.admittedBySubscriberID(id)
		if sess == nil {
			continue
		}
		policy := srv.sessions.ratePolicyFor(sess)
		local, ok := policy.(subscriber.LocalRatePolicy)
		if !ok {
			return nil, nil, nil, fmt.Errorf("subscriber %q does not use local PPPoE rate enforcement", id)
		}
		if local == nil {
			return nil, nil, nil, fmt.Errorf("subscriber %q does not use local PPPoE rate enforcement", id)
		}
		return srv, sess, local, nil
	}
	return nil, nil, nil, fmt.Errorf("subscriber %q has no active PPPoE session", id)
}

func (st *SessionTable) admittedBySubscriberID(id string) *Session {
	st.mu.Lock()
	defer st.mu.Unlock()
	for _, s := range st.sessions {
		if s.SubscriberID == id && s.State != StateTeardown {
			return s
		}
	}
	return nil
}

func (s *Subsystem) prepareRateLocked(request pppoeRateRequest, peer netip.Addr) (any, error) {
	if s.ratePending != nil {
		tx := s.ratePending.transaction()
		if tx.peer == peer && tx.request == request {
			return map[string]string{pppoeRateTokenKey: tx.token}, nil
		}
		if !s.sessionDepartedForTx(tx) {
			return nil, errors.New("another subscriber rate transaction is pending")
		}
		s.clearTransactionIfLocked(tx)
	}
	parsedID, err := subscriber.ParseID(request.SubscriberID)
	if err != nil {
		return nil, err
	}
	if parsedID != subscriber.AccessPPPoE {
		return nil, fmt.Errorf("subscriber %q is not a PPPoE session", request.SubscriberID)
	}
	srv, sess, local, err := s.sessionBySubscriberID(request.SubscriberID)
	if err != nil {
		return nil, err
	}
	if request.Mode != "" {
		mode, ok := coreshaper.ParseMode(request.Mode)
		if !ok {
			return nil, fmt.Errorf("pppoe: unsupported shaper mode %q", request.Mode)
		}
		if mode != coreshaper.ModePolicer {
			return nil, fmt.Errorf("pppoe: local dataplane supports mode policer, not %q", request.Mode)
		}
	}
	download := request.DownloadRate
	upload := request.UploadRate
	if regSess, ok := subscriber.DefaultRegistry.Get(request.SubscriberID); ok {
		if download == 0 {
			download = regSess.DownloadRate
		}
		if upload == 0 {
			upload = regSess.UploadRate
		}
	}
	rates, err := subscriber.NewDirectionalRates(download, upload)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	localTx, err := local.Prepare(ctx, rates)
	if err != nil {
		if localTx != nil {
			rbCtx, rbCancel := context.WithTimeout(context.Background(), 5*time.Second)
			err = errors.Join(err, localTx.Rollback(rbCtx))
			rbCancel()
		}
		return nil, err
	}
	tx := &pppoeRateTransaction{
		request: request,
		token:   rand.Text(),
		peer:    peer,
		server:  srv,
		session: sess,
		localTx: localTx,
		rates:   rates,
		expires: s.rateTime().Add(pppoeRateTransactionLifetime),
	}
	s.ratePending = tx
	return map[string]string{pppoeRateTokenKey: tx.token}, nil
}

func (s *Subsystem) rateTokenLocked(request pppoeRateRequest, peer netip.Addr) (pppoeRateChange, error) {
	candidates := []pppoeRateChange{s.ratePending}
	if s.ratePending == nil {
		candidates = append(candidates, s.rateLast)
	}
	for _, change := range candidates {
		if change == nil {
			continue
		}
		tx := change.transaction()
		if tx.token == request.Token && tx.peer == peer {
			return change, nil
		}
	}
	return nil, errors.New("rate transaction token does not belong to this source peer")
}

func (s *Subsystem) applyRateLocked(request pppoeRateRequest, peer netip.Addr) (any, error) {
	change, err := s.rateTokenLocked(request, peer)
	if err != nil {
		return nil, err
	}
	tx := change.transaction()
	if _, applied := change.(*pppoeAppliedRate); applied {
		return map[string]string{pppoeRateTokenKey: tx.token}, nil
	}
	if _, prepared := change.(*pppoeRateTransaction); !prepared {
		return nil, errors.New("rate transaction is no longer prepared")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := tx.localTx.Apply(ctx); err != nil {
		rbCtx, rbCancel := context.WithTimeout(context.Background(), 5*time.Second)
		rbErr := tx.localTx.Rollback(rbCtx)
		rbCancel()
		if rbErr == nil {
			s.rateLast, s.ratePending = &pppoeRolledBackRate{tx}, nil
		} else {
			if s.sessionDepartedForTx(tx) {
				s.clearTransactionIfLocked(tx)
			}
			err = errors.Join(err, rbErr)
		}
		return nil, err
	}
	s.ratePending = &pppoeAppliedRate{tx}
	return map[string]string{pppoeRateTokenKey: tx.token}, nil
}

func (s *Subsystem) rollbackRateLocked(request pppoeRateRequest, peer netip.Addr) (any, error) {
	change, err := s.rateTokenLocked(request, peer)
	if err != nil {
		return nil, err
	}
	if _, restored := change.(*pppoeRolledBackRate); restored {
		return map[string]string{pppoeRateTokenKey: change.transaction().token}, nil
	}
	return s.restoreRateLocked(change)
}

func (s *Subsystem) restoreRateLocked(change pppoeRateChange) (any, error) {
	tx := change.transaction()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := tx.localTx.Rollback(ctx); err != nil {
		if s.sessionDepartedForTx(tx) {
			s.clearTransactionIfLocked(tx)
		}
		return nil, fmt.Errorf("restore previous PPPoE subscriber rate: %w", err)
	}
	s.rateLast, s.ratePending = &pppoeRolledBackRate{tx}, nil
	return map[string]string{pppoeRateTokenKey: tx.token}, nil
}

func (s *Subsystem) commitRateLocked(request pppoeRateRequest, peer netip.Addr) (any, error) {
	change, err := s.rateTokenLocked(request, peer)
	if err != nil {
		return nil, err
	}
	tx := change.transaction()
	if _, committed := change.(*pppoeCommittedRate); committed {
		return map[string]string{pppoeRateTokenKey: tx.token}, nil
	}
	if _, applied := change.(*pppoeAppliedRate); !applied {
		return nil, errors.New("rate transaction has not been applied")
	}
	if tx.server.sessions.ratePolicyFor(tx.session) == nil {
		return nil, errors.New("subscriber PPPoE session is no longer active")
	}
	if err := tx.localTx.Commit(); err != nil {
		return nil, err
	}
	if regSess, ok := subscriber.DefaultRegistry.Get(tx.request.SubscriberID); ok {
		regSess.DownloadRate = tx.rates.Download()
		regSess.UploadRate = tx.rates.Upload()
		subscriber.DefaultRegistry.Add(&regSess)
	}
	s.rateLast, s.ratePending = &pppoeCommittedRate{tx}, nil
	return map[string]string{pppoeRateTokenKey: tx.token}, nil
}
