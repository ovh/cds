package resources

import (
	"time"

	"github.com/ovh/cds/sdk"
)

var memoryThresholds = []float64{0.80, 0.90, 0.95}

const peakGrowthThreshold = 0.10

type sendKind int

const (
	sendNone sendKind = iota
	sendPeriodic
	sendImmediate
)

// sendPolicy: see job-resource-report.md §1.4.
type sendPolicy struct {
	period      time.Duration
	minInterval time.Duration

	lastSend      time.Time
	lastImmediate time.Time
	crossed       int
	// pending is an immediate send not done yet, because of the rate limit or a failure.
	pending bool
	// Values carried by the last successful send.
	sentPeak int64
	sentOOM  int64
}

func newSendPolicy(period, minInterval time.Duration, now time.Time, initial sdk.V2JobResourceUsage) *sendPolicy {
	return &sendPolicy{
		period:      period,
		minInterval: minInterval,
		lastSend:    now,
		sentPeak:    initial.MemoryPeak,
		sentOOM:     initial.OOMKills,
	}
}

// decide records the send times up front, so that a failing API is not retried faster than allowed.
func (p *sendPolicy) decide(now time.Time, u sdk.V2JobResourceUsage) sendKind {
	if limit := float64(u.MemoryLimit); limit > 0 {
		for p.crossed < len(memoryThresholds) && float64(u.MemoryPeak) >= memoryThresholds[p.crossed]*limit {
			p.crossed++
			p.pending = true
		}
		if float64(u.MemoryPeak-p.sentPeak) > peakGrowthThreshold*limit {
			p.pending = true
		}
	}
	if u.OOMKills > p.sentOOM {
		p.pending = true
	}

	if p.pending && (p.lastImmediate.IsZero() || now.Sub(p.lastImmediate) >= p.minInterval) {
		p.lastImmediate, p.lastSend = now, now
		return sendImmediate
	}
	if now.Sub(p.lastSend) >= p.period {
		p.lastSend = now
		return sendPeriodic
	}
	return sendNone
}

func (p *sendPolicy) confirm(u sdk.V2JobResourceUsage) {
	p.pending = false
	p.sentPeak = u.MemoryPeak
	p.sentOOM = u.OOMKills
}
