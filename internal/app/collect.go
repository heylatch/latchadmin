package app

import (
	"context"
	"sync"
	"time"

	"github.com/heylatch/latchadmin/internal/metrics"
	"github.com/heylatch/latchadmin/internal/store"
	"github.com/heylatch/latchadmin/internal/supervisor"
)

// collect takes one sample of the machine and of every server. It's light on purpose: a few system calls, and
// once a minute a quiet "status" and "resmon" to each running server. The alert rules are checked against it.
func (a *App) collect(_ context.Context) {
	now := time.Now()
	dir := a.DataDir
	var servers []store.Server
	servers = a.Store.Servers()
	if len(servers) > 0 {
		dir = servers[0].Dir
	}
	hs, info := a.host.Sample(dir)
	a.Metrics.Add("host", hs)
	a.Metrics.SetHost(info)
	a.refresh(servers, now)
	for _, sv := range servers {
		p := a.Proc(sv.ID)
		st := p.Status()
		smp := metrics.Sample{T: now.Unix(), Players: -1}
		if st.State == supervisor.Running || st.State == supervisor.Starting || st.State == supervisor.Stopping {
			st = p.Sample()
			smp.Up, smp.CPU, smp.Mem = true, float32(st.CPU), st.MemBytes
			if st.Players != nil {
				smp.Players = int16(*st.Players)
				a.recordPlayers(sv, *st.Players)
			}
		}
		a.Metrics.Add(sv.ID, smp)
	}
	a.checkAlerts(servers, hs, info, now)
}

// refreshEvery is how often a running server is asked for its player count and resource table.
const refreshEvery = time.Minute

// refresh asks the running servers that are due for their player count and resource table, a few at a time (each
// answer can take seconds), and waits for them. Due is a per-server time, not a slot on the clock, so a late tick
// doesn't skip a minute.
func (a *App) refresh(servers []store.Server, now time.Time) {
	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	for _, sv := range servers {
		p := a.Proc(sv.ID)
		st := p.Status()
		if st.State != supervisor.Running {
			continue
		}
		a.refreshMu.Lock()
		if a.lastRefresh == nil {
			a.lastRefresh = map[string]time.Time{}
		}
		// A little early is fine: ticks come every 15 seconds and shouldn't miss one by a hair.
		due := now.Sub(a.lastRefresh[sv.ID]) >= refreshEvery-metrics.Interval/2
		if due {
			a.lastRefresh[sv.ID] = now
		}
		a.refreshMu.Unlock()
		if !due {
			continue
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(id string, p *supervisor.Proc, st supervisor.Status) {
			defer func() {
				if r := recover(); r != nil {
					a.Logf("refreshing server %s panicked: %v", id, r)
				}
				<-sem
				wg.Done()
			}()
			n, ok := p.RefreshPlayers()
			a.waits.addSample(id, playerSample{At: time.Now(), N: n, OK: ok})
			a.sampleResources(id, st)
		}(sv.ID, p, st)
	}
	wg.Wait()
}
