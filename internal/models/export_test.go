package models

import "time"

func (g *Gate) SetClock(now func() time.Time) { g.now = now }

func (g *Gate) SetAfter(after func(time.Duration) <-chan time.Time) { g.relay.after = after }

var SchemaMismatch = schemaMismatch
