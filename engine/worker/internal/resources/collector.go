// Package resources measures the job resource usage on the worker, see specs/job-resource-report.md §1.3.
package resources

import (
	"context"
	"sync"
	"time"

	"github.com/rockbears/log"

	"github.com/ovh/cds/sdk"
)

const (
	sampleInterval  = time.Second
	reportPeriod    = 30 * time.Second
	immediateMinGap = 5 * time.Second
	sendTimeout     = 10 * time.Second
)

type Sender func(ctx context.Context, usage sdk.V2JobResourceUsage) error

// A Collector without probe, as on systems other than Linux, does nothing.
type Collector struct {
	probe  *probe
	send   Sender
	now    func() time.Time
	agg    *aggregator
	policy *sendPolicy

	cancel   context.CancelFunc
	done     chan struct{}
	stopOnce sync.Once
}

// Start starts sampling the usage until Finish or Stop is called. It returns a Collector doing nothing
// when measuring fails to start.
func Start(ctx context.Context, send Sender) (c *Collector) {
	c = &Collector{}
	defer guard(ctx)
	p := systemProbe()
	if p == nil {
		return c
	}
	log.Info(ctx, "resources> measuring the job resource usage in %s mode", p.mode)
	started := newCollector(p, send, time.Now)
	ctx, started.cancel = context.WithCancel(ctx)
	started.done = make(chan struct{})
	go started.run(ctx)
	return started
}

// guard keeps a failure of the measure from ever reaching the job, which then runs unmeasured.
func guard(ctx context.Context) {
	if r := recover(); r != nil {
		log.Warn(ctx, "resources> measuring the job resource usage stopped: %v", r)
	}
}

func newCollector(p *probe, send Sender, now func() time.Time) *Collector {
	c := &Collector{probe: p, send: send, now: now}
	t := now()
	c.agg = newAggregator(p.mode == modeContainer, t, p.read())
	c.policy = newSendPolicy(reportPeriod, immediateMinGap, t, c.agg.usage())
	return c
}

func (c *Collector) run(ctx context.Context) {
	defer close(c.done)
	defer guard(ctx)
	tick := time.NewTicker(sampleInterval)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			c.step(ctx)
		}
	}
}

func (c *Collector) step(ctx context.Context) {
	now := c.now()
	c.agg.add(now, c.probe.read())
	if !c.agg.measured() {
		return
	}
	u := c.agg.usage()
	if c.policy.decide(now, u) == sendNone {
		return
	}
	if c.sendUsage(ctx, u) {
		c.policy.confirm(u)
	}
}

func (c *Collector) sendUsage(ctx context.Context, u sdk.V2JobResourceUsage) bool {
	ctx, cancel := context.WithTimeout(ctx, sendTimeout)
	defer cancel()
	if err := c.send(ctx, u); err != nil {
		log.Warn(ctx, "resources> unable to send the job resource usage: %v", err)
		return false
	}
	return true
}

// Stop stops sampling without sending anything more. It can be called several times.
func (c *Collector) Stop() {
	if c.probe == nil {
		return
	}
	c.stopOnce.Do(func() {
		if c.cancel != nil {
			c.cancel()
			<-c.done
		}
	})
}

// Finish sends the final usage even if ctx is cancelled: a cancelled job still has a report to complete.
func (c *Collector) Finish(ctx context.Context) {
	if c.probe == nil {
		return
	}
	defer guard(ctx)
	c.Stop()
	c.agg.add(c.now(), c.probe.read())
	if !c.agg.measured() {
		return
	}
	c.sendUsage(context.WithoutCancel(ctx), c.agg.usage())
}
