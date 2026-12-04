package swarm

import (
	"context"
	"errors"
	"sync"
	"time"

	docker "github.com/moby/moby/client"
	"github.com/rockbears/log"

	"github.com/ovh/cds/sdk"
)

const (
	enginePauseMin = time.Minute
	enginePauseMax = 10 * time.Minute
)

// enginePause stops the hatchery from starting containers on a docker engine that does not answer in time. Its
// duration doubles each time the engine still does not answer once it is over, and a container that starts resets it.
type enginePause struct {
	mu       sync.Mutex
	until    time.Time
	duration time.Duration
}

// engineUnresponsive tells if err means that the docker engine did not answer in time, the docker client reporting
// response timeouts as connection failures. A cancelled context is not the engine's fault.
func engineUnresponsive(err error) bool {
	cause := sdk.Cause(err)
	return docker.IsErrConnectionFailed(cause) || errors.Is(cause, context.DeadlineExceeded)
}

// checkAnswer pauses the engine when err tells that it did not answer in time.
func (c *dockerClient) checkAnswer(ctx context.Context, err error) {
	if err == nil || !engineUnresponsive(err) {
		return
	}
	c.pause.mu.Lock()
	defer c.pause.mu.Unlock()
	if time.Now().Before(c.pause.until) {
		return
	}
	c.pause.duration = min(max(2*c.pause.duration, enginePauseMin), enginePauseMax)
	c.pause.until = time.Now().Add(c.pause.duration)
	log.Warn(ctx, "hatchery> swarm> docker engine %s did not answer, no container is started on it for %v: %v", c.name, c.pause.duration, err)
}

func (c *dockerClient) answered() {
	c.pause.mu.Lock()
	defer c.pause.mu.Unlock()
	c.pause.duration = 0
}

func (c *dockerClient) paused() bool {
	c.pause.mu.Lock()
	defer c.pause.mu.Unlock()
	return time.Now().Before(c.pause.until)
}

// available tells if the hatchery can start containers on the engine.
func (c *dockerClient) available() bool {
	return !c.drained.Load() && !c.paused()
}
