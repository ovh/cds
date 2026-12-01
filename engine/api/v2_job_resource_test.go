package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/rockbears/yaml"
	"github.com/stretchr/testify/require"

	"github.com/ovh/cds/engine/api/authentication"
	"github.com/ovh/cds/engine/api/hatchery"
	"github.com/ovh/cds/engine/api/rbac"
	"github.com/ovh/cds/engine/api/region"
	"github.com/ovh/cds/engine/api/test/assets"
	"github.com/ovh/cds/engine/gorpmapper"
	"github.com/ovh/cds/sdk"
)

func insertJobResourceTestHatchery(t *testing.T, ctx context.Context, db gorpmapper.SqlExecutorWithTx, reg sdk.Region) (sdk.Hatchery, *sdk.AuthHatcheryConsumer, string) {
	hatch := sdk.Hatchery{ModelType: "docker", Name: sdk.RandomString(10)}
	require.NoError(t, hatchery.Insert(ctx, db, &hatch))
	rbacYaml := fmt.Sprintf("name: perm-%s\nhatcheries:\n- role: %s\n  region: %s\n  hatchery: %s\n", hatch.Name, sdk.HatcheryRoleSpawn, reg.Name, hatch.Name)
	var r sdk.RBAC
	require.NoError(t, yaml.Unmarshal([]byte(rbacYaml), &r))
	r.Hatcheries[0].RegionID = reg.ID
	r.Hatcheries[0].HatcheryID = hatch.ID
	require.NoError(t, rbac.Insert(ctx, db, &r))
	consumer, err := authentication.NewConsumerHatchery(ctx, db, hatch)
	require.NoError(t, err)
	session, err := authentication.NewSession(ctx, db, &consumer.AuthConsumer, time.Hour)
	require.NoError(t, err)
	jwt, err := authentication.NewSessionJWT(session, "")
	require.NoError(t, err)
	return hatch, consumer, jwt
}

func TestHatcheryCapacity(t *testing.T) {
	api, db, _ := newTestAPI(t)
	ctx := context.TODO()

	db.Exec("DELETE FROM rbac")
	db.Exec("DELETE FROM region")
	require.NoError(t, api.Cache.DeleteAll("hatchery:capacity:*"))

	admin, adminPwd := assets.InsertAdminUser(t, db)
	lambda, lambdaPwd := assets.InsertLambdaUser(t, db)
	reg := sdk.Region{Name: "default"}
	require.NoError(t, region.Insert(ctx, db, &reg))
	hatch, _, hatchJWT := insertJobResourceTestHatchery(t, ctx, db, reg)

	capacity := sdk.HatcheryCapacity{Region: "default", ModelType: "docker", Workers: 3, MaxWorkers: 10, LimitReached: []string{sdk.HatcheryLimitWorkers}}
	uri := api.Router.GetRouteV2("POST", api.postHatcheryCapacityHandler, nil)
	require.NotEmpty(t, uri)
	w := httptest.NewRecorder()
	api.Router.Mux.ServeHTTP(w, assets.NewJWTAuthentifiedRequest(t, hatchJWT, "POST", uri, capacity))
	require.Equal(t, 204, w.Code)

	uri = api.Router.GetRouteV2("GET", api.getHatcheriesCapacityHandler, nil)
	require.NotEmpty(t, uri)
	w = httptest.NewRecorder()
	api.Router.Mux.ServeHTTP(w, assets.NewAuthentifiedRequest(t, lambda, lambdaPwd, "GET", uri, nil))
	require.Equal(t, 403, w.Code)

	w = httptest.NewRecorder()
	api.Router.Mux.ServeHTTP(w, assets.NewAuthentifiedRequest(t, admin, adminPwd, "GET", uri, nil))
	require.Equal(t, 200, w.Code)
	var views []sdk.HatcheryCapacityView
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &views))
	var found bool
	for _, v := range views {
		if v.HatcheryName == hatch.Name {
			found = true
			require.NotNil(t, v.Capacity)
			require.Equal(t, capacity, *v.Capacity)
		}
	}
	require.True(t, found)
}
