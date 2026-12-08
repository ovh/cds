package sdk_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ovh/cds/sdk"
)

func TestLowestUserRing(t *testing.T) {
	tests := []struct {
		name     string
		userRing string
		chosen   string
		expected string
	}{
		{"no ring chosen acts as user", sdk.UserRingAdmin, "", sdk.UserRingUser},
		{"maintainer chosen", sdk.UserRingAdmin, sdk.UserRingMaintainer, sdk.UserRingMaintainer},
		{"admin chosen", sdk.UserRingAdmin, sdk.UserRingAdmin, sdk.UserRingAdmin},
		{"chosen ring capped by user ring", sdk.UserRingMaintainer, sdk.UserRingAdmin, sdk.UserRingMaintainer},
		{"unknown chosen ring acts as user", sdk.UserRingAdmin, "ROOT", sdk.UserRingUser},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.expected, sdk.LowestUserRing(tt.userRing, tt.chosen))
		})
	}
}
