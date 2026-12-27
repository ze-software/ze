// Design: docs/research/vpp-deployment-reference.md -- pinned native transports
// Related: process_peer.go -- retained resource leases; stats_conn.go -- stats socket
package vpp

import (
	"errors"
	"sync"

	"go.fd.io/govpp/adapter"
	"go.fd.io/govpp/core"
)

type processAPIConnection struct {
	*core.Connection
	peer *processWitness
	once sync.Once
}

func (c *processAPIConnection) processPeer() *processWitness { return c.peer }
func (c *processAPIConnection) Disconnect() {
	c.once.Do(func() {
		c.Connection.Disconnect()
		if err := c.peer.release(); err != nil {
			reportProcessFailure(c.peer, "descriptor-close", err)
		}
	})
}

type processStatsConnection struct {
	*core.StatsConnection
	raw  adapter.StatsAPI
	peer *processWitness
	once sync.Once
}

func (c *processStatsConnection) processPeer() *processWitness { return c.peer }

// DumpStats queries raw statistics entries through the pinned StatsAPI client.
func (c *processStatsConnection) DumpStats(patterns ...string) ([]adapter.StatEntry, error) {
	if c == nil {
		return nil, errors.New("vpp: stats connection is nil")
	}
	if c.raw == nil {
		return nil, errors.New("vpp: stats connection has no raw stats client")
	}
	return c.raw.DumpStats(patterns...)
}
func (c *processStatsConnection) Disconnect() {
	c.once.Do(func() {
		c.StatsConnection.Disconnect()
		if err := c.peer.release(); err != nil {
			reportProcessFailure(c.peer, "descriptor-close", err)
		}
	})
}
