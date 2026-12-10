package main

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ovh/cds/engine/hatchery/tart"
)

// The common provisioning defaults (10 workers) exceed what a Mac runs: once
// the operator sets what only they know (the hatchery token and the tart-api
// certificate fingerprint), the generated configuration of the tart hatchery
// must pass its own check.
func TestConfigBootstrapTartHatcheryIsValid(t *testing.T) {
	conf := configBootstrap([]string{"hatchery:tart"})
	require.NotNil(t, conf.Hatchery.Tart)

	cfg := *conf.Hatchery.Tart
	cfg.API.TokenV2 = "token"
	require.Len(t, cfg.Endpoints, 1)
	cfg.Endpoints[0].CertFingerprint = strings.Repeat("ab", 32)
	require.NoError(t, tart.New().CheckConfiguration(cfg))
	require.Equal(t, []string{"darwin/arm64"}, cfg.OSArch)
}
