package sdk

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func secretConfig() IntegrationConfig {
	return IntegrationConfig{
		"token": {Type: IntegrationConfigTypePassword, Value: "s3cr3t"},
		"url":   {Type: IntegrationConfigTypeString, Value: "https://registry.example.com"},
	}
}

func applicationWithSecrets() Application {
	return Application{
		Name: "api",
		Variables: []ApplicationVariable{
			{Name: "password", Type: SecretVariable, Value: "s3cr3t"},
			{Name: "region", Type: StringVariable, Value: "eu"},
		},
		Keys: []ApplicationKey{{Name: "app-key", Public: "public-part", Private: "private-part"}},
		RepositoryStrategy: RepositoryStrategy{
			User:          "bot",
			Password:      "s3cr3t",
			SSHKey:        "app-key",
			SSHKeyContent: "private-part",
		},
		DeploymentStrategies: map[string]IntegrationConfig{"registry": secretConfig()},
	}
}

func TestApplicationWithoutSecrets(t *testing.T) {
	app := applicationWithSecrets()
	masked := app.WithoutSecrets()

	require.Equal(t, PasswordPlaceholder, masked.Variables[0].Value)
	require.Equal(t, "eu", masked.Variables[1].Value, "what is not a secret is kept")
	require.Equal(t, PasswordPlaceholder, masked.Keys[0].Private)
	require.Equal(t, "public-part", masked.Keys[0].Public)
	require.Equal(t, PasswordPlaceholder, masked.RepositoryStrategy.Password)
	require.Equal(t, PasswordPlaceholder, masked.RepositoryStrategy.SSHKeyContent)
	require.Equal(t, "bot", masked.RepositoryStrategy.User)
	require.Equal(t, "app-key", masked.RepositoryStrategy.SSHKey)
	require.Equal(t, PasswordPlaceholder, masked.DeploymentStrategies["registry"]["token"].Value)
	require.Equal(t, "https://registry.example.com", masked.DeploymentStrategies["registry"]["url"].Value)

	require.Equal(t, applicationWithSecrets(), app, "the application masked is left untouched")
}

func TestWorkflowWithoutSecrets(t *testing.T) {
	integration := ProjectIntegration{Name: "registry", Config: secretConfig()}
	w := Workflow{
		Name:                "workflow1",
		Applications:        map[int64]Application{1: applicationWithSecrets()},
		Environments:        map[int64]Environment{1: {Name: "prod", Variables: []EnvironmentVariable{{Name: "password", Type: SecretVariable, Value: "s3cr3t"}}, Keys: []EnvironmentKey{{Name: "env-key", Private: "private-part"}}}},
		ProjectIntegrations: map[int64]ProjectIntegration{1: integration},
		Integrations:        []WorkflowProjectIntegration{{ProjectIntegration: integration, Config: secretConfig()}},
	}

	masked := w.WithoutSecrets()

	require.Equal(t, PasswordPlaceholder, masked.Applications[1].Variables[0].Value)
	require.Equal(t, PasswordPlaceholder, masked.Environments[1].Variables[0].Value)
	require.Equal(t, PasswordPlaceholder, masked.Environments[1].Keys[0].Private)
	require.Equal(t, PasswordPlaceholder, masked.ProjectIntegrations[1].Config["token"].Value)
	require.Equal(t, PasswordPlaceholder, masked.Integrations[0].ProjectIntegration.Config["token"].Value)
	require.Equal(t, PasswordPlaceholder, masked.Integrations[0].Config["token"].Value)

	require.Equal(t, "s3cr3t", w.Applications[1].Variables[0].Value, "the workflow masked is left untouched")
	require.Equal(t, "s3cr3t", w.ProjectIntegrations[1].Config["token"].Value)
	require.Equal(t, "s3cr3t", w.Integrations[0].Config["token"].Value)
}

func TestProjectWithoutSecrets(t *testing.T) {
	p := Project{
		Key:       "PROJ",
		Variables: []ProjectVariable{{Name: "password", Type: SecretVariable, Value: "s3cr3t"}},
		Keys:      []ProjectKey{{Name: "proj-ssh-proj", Private: "private-part"}},
	}
	masked := p.WithoutSecrets()

	require.Equal(t, PasswordPlaceholder, masked.Variables[0].Value)
	require.Equal(t, PasswordPlaceholder, masked.Keys[0].Private)
	require.Equal(t, "s3cr3t", p.Variables[0].Value)
	require.Equal(t, "private-part", p.Keys[0].Private)
}

func TestWithoutSecrets_EmptyStaysEmpty(t *testing.T) {
	require.Nil(t, IntegrationConfig(nil).WithoutSecrets())
	require.Equal(t, "", ApplicationKey{}.WithoutSecrets().Private, "no placeholder stands for a secret that was not there")
	require.Nil(t, Application{}.WithoutSecrets().Variables)
}
