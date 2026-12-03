package resources

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ovh/cds/sdk"
)

func at(s int) time.Time { return t0.Add(time.Duration(s) * time.Second) }

func mem(peak, limit int64) sdk.V2JobResourceUsage {
	return sdk.V2JobResourceUsage{MemoryPeak: peak, MemoryCurrent: peak, MemoryLimit: limit}
}

// decideAndSend confirms the send as a successful one.
func decideAndSend(p *sendPolicy, s int, u sdk.V2JobResourceUsage) sendKind {
	k := p.decide(at(s), u)
	if k != sendNone {
		p.confirm(u)
	}
	return k
}

func TestPolicyPeriodic(t *testing.T) {
	p := newSendPolicy(30*time.Second, 5*time.Second, at(0), mem(100, 1000))
	require.Equal(t, sendNone, decideAndSend(p, 29, mem(100, 1000)))
	require.Equal(t, sendPeriodic, decideAndSend(p, 30, mem(100, 1000)))
	require.Equal(t, sendNone, decideAndSend(p, 59, mem(100, 1000)))
	require.Equal(t, sendPeriodic, decideAndSend(p, 60, mem(100, 1000)))
}

func TestPolicyMemoryThresholds(t *testing.T) {
	p := newSendPolicy(30*time.Second, 5*time.Second, at(0), mem(750, 1000))

	require.Equal(t, sendImmediate, decideAndSend(p, 1, mem(800, 1000)), "80 %")
	require.Equal(t, sendNone, decideAndSend(p, 7, mem(860, 1000)), "each threshold once")
	require.Equal(t, sendImmediate, decideAndSend(p, 8, mem(900, 1000)), "90 %")
	require.Equal(t, sendNone, decideAndSend(p, 9, mem(950, 1000)), "95 % within the rate limit")
	require.Equal(t, sendNone, decideAndSend(p, 12, mem(950, 1000)))
	require.Equal(t, sendImmediate, decideAndSend(p, 13, mem(950, 1000)), "sent when the window reopens")
	require.Equal(t, sendNone, decideAndSend(p, 20, mem(990, 1000)))
	require.Equal(t, 3, p.crossed)
}

func TestPolicySeveralThresholdsAtOnce(t *testing.T) {
	p := newSendPolicy(30*time.Second, 5*time.Second, at(0), mem(100, 1000))
	require.Equal(t, sendImmediate, decideAndSend(p, 1, mem(960, 1000)))
	require.Equal(t, 3, p.crossed)
	require.Equal(t, sendNone, decideAndSend(p, 10, mem(970, 1000)))
}

func TestPolicyPeakGrowth(t *testing.T) {
	p := newSendPolicy(30*time.Second, 5*time.Second, at(0), mem(100, 1000))
	require.Equal(t, sendNone, decideAndSend(p, 1, mem(200, 1000)), "exactly 10 % is not more than 10 %")
	require.Equal(t, sendImmediate, decideAndSend(p, 2, mem(201, 1000)))
	require.Equal(t, sendNone, decideAndSend(p, 10, mem(300, 1000)), "growth is measured from the last send")
	require.Equal(t, sendImmediate, decideAndSend(p, 11, mem(302, 1000)))
}

func TestPolicyPeakGrowthFromPeriodicSend(t *testing.T) {
	p := newSendPolicy(30*time.Second, 5*time.Second, at(0), mem(100, 1000))
	require.Equal(t, sendNone, decideAndSend(p, 29, mem(150, 1000)))
	require.Equal(t, sendPeriodic, decideAndSend(p, 30, mem(190, 1000)))
	require.Equal(t, sendNone, decideAndSend(p, 31, mem(250, 1000)))
}

func TestPolicyOOMKill(t *testing.T) {
	p := newSendPolicy(30*time.Second, 5*time.Second, at(0), sdk.V2JobResourceUsage{})
	require.Equal(t, sendImmediate, decideAndSend(p, 1, sdk.V2JobResourceUsage{OOMKills: 1}))
	require.Equal(t, sendNone, decideAndSend(p, 10, sdk.V2JobResourceUsage{OOMKills: 1}))
	require.Equal(t, sendImmediate, decideAndSend(p, 11, sdk.V2JobResourceUsage{OOMKills: 2}))
	require.Equal(t, sendNone, decideAndSend(p, 12, sdk.V2JobResourceUsage{OOMKills: 3}), "rate limited")
	require.Equal(t, sendImmediate, decideAndSend(p, 16, sdk.V2JobResourceUsage{OOMKills: 3}))
}

func TestPolicyNoMemoryLimit(t *testing.T) {
	p := newSendPolicy(30*time.Second, 5*time.Second, at(0), mem(100, 0))
	require.Equal(t, sendNone, decideAndSend(p, 1, mem(1<<40, 0)))
	require.Equal(t, 0, p.crossed)
}

func TestPolicyFailedImmediateSendIsRetried(t *testing.T) {
	p := newSendPolicy(30*time.Second, 5*time.Second, at(0), sdk.V2JobResourceUsage{})
	u := sdk.V2JobResourceUsage{OOMKills: 1}
	require.Equal(t, sendImmediate, p.decide(at(1), u)) // not confirmed: the send failed
	require.Equal(t, sendNone, p.decide(at(2), u))
	require.Equal(t, sendImmediate, p.decide(at(6), u))
	p.confirm(u)
	require.Equal(t, sendNone, p.decide(at(12), u))
}
