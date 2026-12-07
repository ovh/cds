package event

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ovh/cds/sdk"
)

// The version set on an integration is the only way to reach a broker that does
// not speak the default protocol version: it must reach the producer config.
func Test_getKafkaConfig_version(t *testing.T) {
	cfg := sdk.IntegrationConfig{
		"broker url": {Value: "localhost:9092"},
		"topic":      {Value: "mytopic"},
		"version":    {Value: "2.1.1"},
	}
	require.Equal(t, "2.1.1", getKafkaConfig(cfg).Version)

	delete(cfg, "version")
	require.Empty(t, getKafkaConfig(cfg).Version)
}
