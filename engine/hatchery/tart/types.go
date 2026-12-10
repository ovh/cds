package tart

import (
	"gopkg.in/square/go-jose.v2"

	hatcheryCommon "github.com/ovh/cds/engine/hatchery"
	"github.com/ovh/cds/engine/service"
)

// HatcheryConfiguration is the configuration for tart hatchery
type HatcheryConfiguration struct {
	service.HatcheryCommonConfiguration `mapstructure:"commonConfiguration" toml:"commonConfiguration" json:"commonConfiguration"`
	// Endpoints are the tart-api servers, one per Mac
	Endpoints []EndpointConfig `mapstructure:"endpoints" toml:"endpoints" comment:"tart-api servers, one per Mac. The hatchery signs its requests with rsaPrivateKey, as the issuer named like the hatchery" json:"endpoints"`
	// Flavors are the VM sizes jobs and worker models choose from
	Flavors []FlavorConfig `mapstructure:"flavors" toml:"flavors" commented:"true" comment:"VM sizes. A job chooses one with runs-on.flavor, a vm worker model with spec.flavor. Defaults to macos-m (6 CPUs, 16384 MiB) and macos-l (8 CPUs, 22528 MiB), for a Mac with 18 cores and 48 GB running 2 VMs" json:"flavors"`
	// DefaultFlavor used when neither the job nor the worker model sets one, or when they set an unknown one
	DefaultFlavor string `mapstructure:"defaultFlavor" toml:"defaultFlavor" default:"macos-m" commented:"true" comment:"Flavor of the VMs whose job and worker model set none, or set an unknown one" json:"defaultFlavor"`
	// RegistrationTimeout delay after which a VM without a registered worker is deleted
	RegistrationTimeout int `mapstructure:"registrationTimeout" toml:"registrationTimeout" default:"600" commented:"true" comment:"Delete a VM whose worker is not registered after this delay (seconds) from its creation" json:"registrationTimeout"`
}

// EndpointConfig is the tart-api server of one Mac
type EndpointConfig struct {
	URL string `mapstructure:"url" toml:"url" comment:"URL of tart-api, https://<host>:<port>" json:"url"`
	// CertFingerprint pins the self-signed certificate of tart-api
	CertFingerprint string `mapstructure:"certFingerprint" toml:"certFingerprint" comment:"SHA-256 fingerprint of the TLS certificate of tart-api, in hex with or without colons (openssl x509 -noout -fingerprint -sha256). No other certificate is accepted" json:"certFingerprint"`
	Audience        string `mapstructure:"audience" toml:"audience" comment:"Audience configured on tart-api, unique per Mac" json:"audience"`
}

// FlavorConfig is a VM size
type FlavorConfig struct {
	Name      string `mapstructure:"name" toml:"name" json:"name"`
	CPU       int    `mapstructure:"cpu" toml:"cpu" json:"cpu"`
	MemoryMiB int    `mapstructure:"memoryMiB" toml:"memoryMiB" json:"memoryMiB"`
}

// defaultFlavors apply when the configuration sets none. Two macos-l VMs
// leave 2 cores and 4 GB to the host.
var defaultFlavors = []FlavorConfig{
	{Name: "macos-m", CPU: 6, MemoryMiB: 16384},
	{Name: "macos-l", CPU: 8, MemoryMiB: 22528},
}

// HatcheryTart spawns v2 workers in macOS VMs, which tart-api runs with Tart
// on the Macs of its endpoints
type HatcheryTart struct {
	hatcheryCommon.Common
	Config    HatcheryConfiguration
	endpoints []*endpoint
	// signer signs the tokens of the tart-api requests with the hatchery key
	signer jose.Signer
}
