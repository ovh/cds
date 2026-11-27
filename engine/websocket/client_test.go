package websocket

import (
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/require"
	"github.com/tevino/abool"
)

func TestCommonClient_Send_RefusesToQueueBehindAClientThatFellBehind(t *testing.T) {
	c := &CommonClient{uuid: "client", isClosed: abool.NewBool(false)}

	// Stands in for a write in progress on a client that stopped reading: every Send below queues
	// behind it, as they would behind a write waiting on the socket.
	c.mutex.Lock()

	for i := 0; i < maxPendingWrites; i++ {
		go func() { _ = c.Send("message") }()
	}
	require.Eventually(t, func() bool { return c.pending.Load() == maxPendingWrites }, 5*time.Second, time.Millisecond,
		"the writes of a client that does not read should be waiting their turn")

	err := c.Send("one too many")
	require.Error(t, err, "a write past the bound is refused rather than held")
	require.Contains(t, err.Error(), "too far behind")
	require.Equal(t, int64(maxPendingWrites), c.pending.Load(), "a refused write does not count as pending")

	c.mutex.Unlock()
	require.Eventually(t, func() bool { return c.pending.Load() == 0 }, 5*time.Second, time.Millisecond,
		"the writes waiting are released once the client is written to again")
}

func TestCommonClient_Close_DisconnectsThePeer(t *testing.T) {
	closed := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := Upgrader.Upgrade(w, r, nil)
		require.NoError(t, err)
		NewClient(conn).Close()
		close(closed)
	}))
	defer srv.Close()

	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http"), nil)
	require.NoError(t, err)
	defer conn.Close()

	<-closed
	require.NoError(t, conn.SetReadDeadline(time.Now().Add(5*time.Second)))
	_, _, err = conn.ReadMessage()
	require.Error(t, err)
	var netErr net.Error
	require.False(t, errors.As(err, &netErr) && netErr.Timeout(), "the peer of a closed client should see its connection end, not wait for messages: %v", err)
}
