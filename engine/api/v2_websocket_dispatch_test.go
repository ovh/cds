package api

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ovh/cds/engine/websocket"
	"github.com/ovh/cds/sdk"
)

type fakeWebsocketClient struct {
	uuid   string
	closed bool
}

func (c *fakeWebsocketClient) UUID() string                                  { return c.uuid }
func (c *fakeWebsocketClient) Listen(context.Context, *sdk.GoRoutines) error { return nil }
func (c *fakeWebsocketClient) OnMessage(func([]byte))                        {}
func (c *fakeWebsocketClient) Send(interface{}) error                        { return nil }
func (c *fakeWebsocketClient) Close()                                        { c.closed = true }

func apiWithRunWatcher(runID string) (*API, *fakeWebsocketClient, *websocketV2ClientData) {
	a := &API{WSV2Server: &websocketV2Server{
		server:     websocket.NewServer(),
		clientData: make(map[string]*websocketV2ClientData),
	}}
	client := &fakeWebsocketClient{uuid: "client-1"}
	data := newV2ClientData(sdk.AuthUserConsumer{
		AuthConsumerUser: sdk.AuthUserConsumerData{
			AuthentifiedUser:   &sdk.AuthentifiedUser{Ring: sdk.UserRingUser, Username: "user-1"},
			AuthentifiedUserID: "user-1",
		},
	})
	data.filters = webSocketV2Filters{{Type: sdk.WebsocketV2FilterTypeProjectRun, ProjectKey: "KEY", WorkflowRunID: runID}}
	a.WSV2Server.AddClient(client, data)
	return a, client, data
}

// The client watching a run needs no post check: its events are queued as they are read, without a
// goroutine each, so they leave in that order.
func TestWebsocketV2OnMessage_RunWatcherReceivesTheEventsInOrder(t *testing.T) {
	a, _, data := apiWithRunWatcher("run-1")

	types := []sdk.EventType{sdk.EventRunJobEnqueued, sdk.EventRunJobScheduled, sdk.EventRunJobBuilding, sdk.EventRunJobStepUpdated, sdk.EventRunJobEnded}
	for _, eventType := range types {
		a.websocketV2OnMessage(sdk.FullEventV2{Type: eventType, ProjectKey: "KEY", WorkflowRunID: "run-1"})
	}
	a.websocketV2OnMessage(sdk.FullEventV2{Type: sdk.EventRunJobEnded, ProjectKey: "KEY", WorkflowRunID: "another-run"})

	require.Len(t, data.outbox, len(types), "only the events of the watched run are queued")
	for _, eventType := range types {
		e := <-data.outbox
		require.Equal(t, "OK", e.Status)
		require.Equal(t, eventType, e.Event.Type)
	}
}

// A client that does not read what it is sent is dropped, and its connection closed so that it
// connects again, rather than kept open without receiving anything.
func TestWebsocketV2OnMessage_ClientTooFarBehindIsDisconnected(t *testing.T) {
	a, client, data := apiWithRunWatcher("run-1")

	for i := 0; i < websocketV2OutboxSize; i++ {
		a.websocketV2OnMessage(sdk.FullEventV2{Type: sdk.EventRunJobStepUpdated, ProjectKey: "KEY", WorkflowRunID: "run-1"})
	}
	require.Len(t, data.outbox, websocketV2OutboxSize)
	require.False(t, client.closed)

	a.websocketV2OnMessage(sdk.FullEventV2{Type: sdk.EventRunJobStepUpdated, ProjectKey: "KEY", WorkflowRunID: "run-1"})
	require.True(t, client.closed, "the connection of a client too far behind is closed")
	require.Nil(t, a.WSV2Server.GetClientData(client.UUID()), "a client too far behind is removed")
}
