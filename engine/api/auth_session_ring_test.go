package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ovh/cds/engine/api/authentication"
	"github.com/ovh/cds/engine/api/test/assets"
	"github.com/ovh/cds/sdk"
)

func Test_sessionRingForgedCookies(t *testing.T) {
	api, db, _ := newTestAPI(t)

	adminURI := api.Router.GetRoute(http.MethodGet, api.getAdminDatabaseEntityList, nil)
	meURI := api.Router.GetRoute(http.MethodGet, api.getAuthMe, nil)
	send := func(uri, jwt string, cookies map[string]string) *httptest.ResponseRecorder {
		req := assets.NewRequest(t, http.MethodGet, uri, nil)
		req.Header.Set("Authorization", "Bearer "+jwt)
		for name, value := range cookies {
			req.AddCookie(&http.Cookie{Name: name, Value: value})
		}
		rec := httptest.NewRecorder()
		api.Router.Mux.ServeHTTP(rec, req)
		return rec
	}
	sessionID := func(jwt string) string {
		rec := send(meURI, jwt, nil)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		var me sdk.AuthCurrentConsumerResponse
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &me))
		return me.Session.ID
	}
	asAdmin := func(grantID string) map[string]string {
		return map[string]string{sdk.SessionRingCookie: sdk.UserRingAdmin, sdk.SessionAdminGrantCookie: grantID}
	}

	_, adminJWT := assets.InsertAdminUser(t, db)
	_, lambdaJWT := assets.InsertLambdaUser(t, db)

	// An admin with the admin window its browser opened acts as admin
	rec := httptest.NewRecorder()
	api.Router.Mux.ServeHTTP(rec, assets.NewJWTAuthentifiedRequest(t, adminJWT, http.MethodGet, adminURI, nil))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	otherSessionGrant, err := authentication.NewGrant(api.Cache, authentication.GrantAdmin, sdk.UUID())
	require.NoError(t, err)
	mfaGrant, err := authentication.NewGrant(api.Cache, authentication.GrantMFA, sessionID(adminJWT))
	require.NoError(t, err)
	lambdaGrant, err := authentication.NewGrant(api.Cache, authentication.GrantAdmin, sessionID(lambdaJWT))
	require.NoError(t, err)

	tests := []struct {
		name    string
		jwt     string
		cookies map[string]string
	}{
		{"regular user choosing admin", lambdaJWT, map[string]string{sdk.SessionRingCookie: sdk.UserRingAdmin}},
		{"regular user with a made-up admin grant", lambdaJWT, asAdmin(sdk.UUID())},
		{"regular user with an admin grant of their own session", lambdaJWT, asAdmin(lambdaGrant)},
		{"admin choosing admin without admin grant", adminJWT, map[string]string{sdk.SessionRingCookie: sdk.UserRingAdmin}},
		{"admin with a made-up admin grant", adminJWT, asAdmin(sdk.UUID())},
		{"admin with the admin grant of another session", adminJWT, asAdmin(otherSessionGrant)},
		{"admin with their MFA grant as admin grant", adminJWT, asAdmin(mfaGrant)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := send(adminURI, tt.jwt, tt.cookies)
			require.Equal(t, http.StatusForbidden, rec.Code, rec.Body.String())
		})
	}
}

type closeRecordingWebsocketClient struct {
	once   sync.Once
	closed chan struct{}
}

func (c *closeRecordingWebsocketClient) UUID() string                                  { return "test" }
func (c *closeRecordingWebsocketClient) Listen(context.Context, *sdk.GoRoutines) error { return nil }
func (c *closeRecordingWebsocketClient) OnMessage(func([]byte))                        {}
func (c *closeRecordingWebsocketClient) Send(interface{}) error                        { return nil }
func (c *closeRecordingWebsocketClient) Close()                                        { c.once.Do(func() { close(c.closed) }) }

func Test_closeWebsocketWithAdminWindow(t *testing.T) {
	api, _, _ := newTestAPI(t)
	websocketAdminWindowCheckInterval = 10 * time.Millisecond
	t.Cleanup(func() { websocketAdminWindowCheckInterval = time.Minute })

	open := func(sessionRing string) (*closeRecordingWebsocketClient, string) {
		session := &sdk.AuthSession{ID: sdk.UUID()}
		grantID, err := authentication.NewGrant(api.Cache, authentication.GrantAdmin, session.ID)
		require.NoError(t, err)
		req := httptest.NewRequest(http.MethodGet, "/ws", nil)
		req.AddCookie(&http.Cookie{Name: sdk.SessionAdminGrantCookie, Value: grantID})

		ctx, cancel := context.WithCancel(context.TODO())
		t.Cleanup(cancel)
		ctx = context.WithValue(ctx, contextSession, session)
		ctx = context.WithValue(ctx, contextUserConsumer, &sdk.AuthUserConsumer{AuthConsumerUser: sdk.AuthUserConsumerData{
			AuthentifiedUser: &sdk.AuthentifiedUser{Ring: sdk.UserRingAdmin},
			SessionRing:      sessionRing,
		}})

		client := &closeRecordingWebsocketClient{closed: make(chan struct{})}
		api.closeWebsocketWithAdminWindow(ctx, req, client)
		return client, grantID
	}
	isClosed := func(client *closeRecordingWebsocketClient, within time.Duration) bool {
		select {
		case <-client.closed:
			return true
		case <-time.After(within):
			return false
		}
	}

	admin, adminGrant := open(sdk.UserRingAdmin)
	maintainer, maintainerGrant := open(sdk.UserRingMaintainer)
	require.False(t, isClosed(admin, 100*time.Millisecond), "the websocket stays open with the admin window")

	require.NoError(t, authentication.DeleteGrant(api.Cache, authentication.GrantAdmin, adminGrant))
	require.NoError(t, authentication.DeleteGrant(api.Cache, authentication.GrantAdmin, maintainerGrant))
	require.True(t, isClosed(admin, time.Second), "the websocket is closed with the admin window")
	require.False(t, isClosed(maintainer, 100*time.Millisecond), "a session not acting as admin has no admin window to follow")
}
