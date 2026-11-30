package api

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ovh/cds/engine/api/integration"
	"github.com/ovh/cds/engine/api/test/assets"
	"github.com/ovh/cds/sdk"
)

// The placeholders of a password are replaced by the stored value before the update: what is
// written back to the client must not carry that value.
func Test_putProjectIntegrationV2_DoesNotReturnTheStoredSecret(t *testing.T) {
	api, db, router := newTestAPI(t)

	proj := assets.InsertTestProject(t, db, api.Cache, sdk.RandomString(10), sdk.RandomString(10))
	u, pass := assets.InsertAdminUser(t, db)

	// Not an event integration: updating one of those connects to its broker.
	model := sdk.IntegrationModel{
		Name: "secret-test-" + sdk.RandomString(10),
		DefaultConfig: sdk.IntegrationConfig{
			"url":      {Type: sdk.IntegrationConfigTypeString},
			"password": {Type: sdk.IntegrationConfigTypePassword},
		},
	}
	require.NoError(t, integration.InsertModel(db, &model))

	const storedSecret = "stored-secret-value"
	config := model.DefaultConfig.Clone()
	config.SetValue("url", "https://registry.example.com")
	config.SetValue("password", storedSecret)
	pp := sdk.ProjectIntegration{
		Name:               "registry",
		ProjectID:          proj.ID,
		IntegrationModelID: model.ID,
		Model:              model,
		Config:             config,
	}
	require.NoError(t, integration.InsertIntegration(db, &pp))

	// What a client sends back after reading the integration: the password as its placeholder.
	body := sdk.ProjectIntegration{
		Name:               pp.Name,
		IntegrationModelID: model.ID,
		Model:              model,
		Config:             model.DefaultConfig.Clone(),
	}
	body.Config.SetValue("url", "https://registry.example.com")
	body.Config.SetValue("password", sdk.PasswordPlaceholder)

	uri := router.GetRouteV2("PUT", api.putProjectV2IntegrationHandler, map[string]string{
		"projectKey":      proj.Key,
		"integrationName": pp.Name,
	})
	req := assets.NewAuthentifiedRequest(t, u, pass, "PUT", uri, body)
	w := httptest.NewRecorder()
	router.Mux.ServeHTTP(w, req)
	require.Equal(t, 200, w.Code, w.Body.String())

	require.False(t, strings.Contains(w.Body.String(), storedSecret), "the stored password is written back to the client: %s", w.Body.String())
	require.Contains(t, w.Body.String(), sdk.PasswordPlaceholder)
}
