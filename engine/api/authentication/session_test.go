package authentication_test

import (
	"context"
	"testing"
	"time"

	"github.com/go-gorp/gorp"
	jwt "github.com/golang-jwt/jwt/v4"
	"github.com/stretchr/testify/require"

	"github.com/ovh/cds/engine/api/authentication"
	"github.com/ovh/cds/engine/api/authentication/local"
	"github.com/ovh/cds/engine/api/bootstrap"
	"github.com/ovh/cds/engine/api/test"
	"github.com/ovh/cds/engine/api/user"
	"github.com/ovh/cds/engine/service"
	"github.com/ovh/cds/sdk"
)

func Test_CheckSessionJWT(t *testing.T) {
	_, _ = test.SetupPG(t, bootstrap.InitiliazeDB)
	now := time.Now()

	session := &sdk.AuthSession{
		ID:         sdk.UUID(),
		ConsumerID: sdk.UUID(),
		Created:    now,
		ExpireAt:   now.Add(3 * time.Second),
	}

	jwtRaw, err := authentication.NewSessionJWT(session, "")
	require.NoError(t, err)

	_, _, err = service.CheckSessionJWT(jwtRaw, authentication.VerifyJWT)
	require.NoError(t, err)

	time.Sleep(5 * time.Second)

	_, _, err = service.CheckSessionJWT(jwtRaw, authentication.VerifyJWT)
	require.Error(t, err)
	jwtErr, ok := sdk.Cause(err).(*jwt.ValidationError)
	require.True(t, ok)
	require.Equal(t, jwt.ValidationErrorExpired, jwtErr.Errors)
}

func Test_SessionCleaner(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.TODO(), time.Second)
	defer cancel()
	db, _ := test.SetupPG(t, bootstrap.InitiliazeDB)

	authentication.SessionCleaner(ctx, func() *gorp.DbMap { return db.DbMap }, 100*time.Millisecond)
}

func Test_CheckSession(t *testing.T) {
	db, _ := test.SetupPG(t, bootstrap.InitiliazeDB)

	u := sdk.AuthentifiedUser{Username: sdk.RandomString(10)}
	require.NoError(t, user.Insert(context.TODO(), db, &u))

	c, err := local.NewConsumer(context.TODO(), db, u.ID)
	require.NoError(t, err)

	s, err := authentication.NewSession(context.TODO(), db, &c.AuthConsumer, time.Second*3)
	require.NoError(t, err)
	r, err := authentication.CheckSession(context.TODO(), db, s.ID)
	require.NoError(t, err)
	require.Equal(t, s.ID, r.ID)

	_, err = authentication.CheckSession(context.TODO(), db, sdk.UUID())
	require.Error(t, err)
}

func Test_Grant(t *testing.T) {
	_, store := test.SetupPG(t)
	sessionID := sdk.UUID()

	grantID, err := authentication.NewGrant(store, authentication.GrantAdmin, sessionID)
	require.NoError(t, err)

	open, err := authentication.CheckGrant(store, authentication.GrantAdmin, grantID, sessionID)
	require.NoError(t, err)
	require.True(t, open)

	open, err = authentication.CheckGrant(store, authentication.GrantAdmin, grantID, sdk.UUID())
	require.NoError(t, err)
	require.False(t, open, "a grant only opens the window of the session it was given for")

	open, err = authentication.CheckGrant(store, authentication.GrantMFA, grantID, sessionID)
	require.NoError(t, err)
	require.False(t, open, "a grant only opens the window it was given for")

	open, err = authentication.CheckGrant(store, authentication.GrantAdmin, "", sessionID)
	require.NoError(t, err)
	require.False(t, open, "a browser without grant has no window open")

	require.NoError(t, authentication.DeleteGrant(store, authentication.GrantAdmin, grantID))
	open, err = authentication.CheckGrant(store, authentication.GrantAdmin, grantID, sessionID)
	require.NoError(t, err)
	require.False(t, open)
}
