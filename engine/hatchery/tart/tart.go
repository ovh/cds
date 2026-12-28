package tart

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strings"
	"time"

	jwt "github.com/golang-jwt/jwt/v4"
	"github.com/gorilla/mux"
	"github.com/rockbears/log"

	"github.com/ovh/cds/engine/api"
	"github.com/ovh/cds/engine/service"
	"github.com/ovh/cds/sdk"
	"github.com/ovh/cds/sdk/cdsclient"
	"github.com/ovh/cds/sdk/hatchery"
	"github.com/ovh/cds/sdk/jws"
	"github.com/ovh/cds/sdk/telemetry"
)

// New instanciates a new hatchery tart
func New() *HatcheryTart {
	s := new(HatcheryTart)
	s.GoRoutines = sdk.NewGoRoutines(context.Background())
	return s
}

var _ hatchery.InterfaceWithModels = new(HatcheryTart)
var _ hatchery.InterfaceWithCapacity = new(HatcheryTart)

// InitHatchery starts the cleanup routine
func (h *HatcheryTart) InitHatchery(ctx context.Context) error {
	if err := h.Common.Init(ctx, h); err != nil {
		return err
	}
	h.GoRoutines.Run(ctx, "hatchery tart routines", func(ctx context.Context) {
		h.routines(ctx)
	})
	return nil
}

// Init cdsclient config. The hatchery is v2 only: the v1 token is ignored.
func (h *HatcheryTart) Init(config interface{}) (cdsclient.ServiceConfig, error) {
	var cfg cdsclient.ServiceConfig
	sConfig, ok := config.(HatcheryConfiguration)
	if !ok {
		return cfg, sdk.WithStack(fmt.Errorf("invalid tart hatchery configuration"))
	}

	h.Router = &api.Router{
		Mux:    mux.NewRouter(),
		Config: sConfig.HTTP,
	}

	cfg.Host = sConfig.API.HTTP.URL
	cfg.TokenV2 = sConfig.API.TokenV2
	cfg.InsecureSkipVerifyTLS = sConfig.API.HTTP.Insecure
	cfg.RequestSecondsTimeout = sConfig.API.RequestTimeout
	return cfg, nil
}

// ApplyConfiguration apply an object of type HatcheryConfiguration after checking it
func (h *HatcheryTart) ApplyConfiguration(cfg interface{}) error {
	if err := h.CheckConfiguration(cfg); err != nil {
		return err
	}

	var ok bool
	h.Config, ok = cfg.(HatcheryConfiguration)
	if !ok {
		return sdk.WithStack(fmt.Errorf("invalid configuration"))
	}
	h.Config.applyDefaults()

	h.endpoints = nil
	for _, c := range h.Config.Endpoints {
		e, err := newEndpoint(c)
		if err != nil {
			return err
		}
		h.endpoints = append(h.endpoints, e)
	}

	h.Common.Common.ServiceName = h.Config.Name
	h.Common.Common.ServiceType = sdk.TypeHatchery
	h.HTTPURL = h.Config.URL
	h.MaxHeartbeatFailures = h.Config.API.MaxHeartbeatFailures
	var err error
	h.Common.Common.PrivateKey, err = jwt.ParseRSAPrivateKeyFromPEM([]byte(h.Config.RSAPrivateKey))
	if err != nil {
		return fmt.Errorf("unable to parse RSA private Key: %v", err)
	}
	h.signer, err = jws.NewSigner(h.Common.Common.PrivateKey)
	if err != nil {
		return fmt.Errorf("unable to sign with the RSA private Key: %v", err)
	}
	h.Common.Common.Region = h.Config.Provision.Region
	h.Common.Common.IgnoreJobWithNoRegion = h.Config.Provision.IgnoreJobWithNoRegion
	// Sent at signin: the API only dispatches the jobs of this type to the hatchery
	h.Common.Common.ModelType = h.ModelType()

	return nil
}

// applyDefaults supplies the fallbacks of the keys left out of the
// configuration file: struct defaults only apply when a config is generated.
func (c *HatcheryConfiguration) applyDefaults() {
	if len(c.OSArch) == 0 {
		c.OSArch = []string{"darwin/arm64"}
	}
	if len(c.Flavors) == 0 {
		c.Flavors = slices.Clone(defaultFlavors)
	}
	if c.DefaultFlavor == "" {
		c.DefaultFlavor = defaultFlavors[0].Name
	}
	if c.RegistrationTimeout <= 0 {
		c.RegistrationTimeout = 600
	}
}

// Status returns sdk.MonitoringStatus, implements interface service.Service.
// It backs the liveness probe and the heartbeat, so it does not call the
// Macs: a Mac down must not restart the hatchery. Their health is at
// /mon/tart-api.
func (h *HatcheryTart) Status(ctx context.Context) *sdk.MonitoringStatus {
	return h.NewMonitoringStatus()
}

// tartAPIStatus checks each Mac. A Mac that does not answer quickly is an
// alert, so /mon/tart-api answers 503 and a monitoring probe on it alerts.
// Macs are named by their audience: the route may be exposed, their URL not.
func (h *HatcheryTart) tartAPIStatus(ctx context.Context) *sdk.MonitoringStatus {
	m := h.NewMonitoringStatus()
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	for _, e := range h.endpoints {
		s, err := h.status(ctx, e)
		if err != nil {
			log.Warn(ctx, "unable to get the status of %s: %v", e.url, err)
			m.AddLine(sdk.MonitoringStatusLine{Component: e.audience, Value: "unreachable", Status: sdk.MonitoringStatusAlert})
			continue
		}
		m.AddLine(sdk.MonitoringStatusLine{Component: e.audience, Value: fmt.Sprintf("%d/%d VMs", s.RunningVMs, s.MaxVMs), Status: sdk.MonitoringStatusOK})
	}
	return m
}

func (h *HatcheryTart) getTartAPIStatusHandler() service.Handler {
	return func(ctx context.Context, w http.ResponseWriter, r *http.Request) error {
		m := h.tartAPIStatus(ctx)
		return service.WriteJSON(w, m, m.HTTPStatusCode())
	}
}

// CheckConfiguration checks the validity of the configuration object
func (h *HatcheryTart) CheckConfiguration(cfg interface{}) error {
	hconfig, ok := cfg.(HatcheryConfiguration)
	if !ok {
		return sdk.WithStack(fmt.Errorf("invalid hatchery tart configuration"))
	}

	if err := hconfig.Check(); err != nil {
		return sdk.WithStack(fmt.Errorf("invalid hatchery tart configuration: %v", err))
	}

	if hconfig.API.TokenV2 == "" {
		return sdk.WithStack(fmt.Errorf("invalid hatchery tart configuration: the hatchery is v2 only, api.tokenV2 is mandatory"))
	}

	if len(hconfig.Endpoints) == 0 {
		return sdk.WithStack(fmt.Errorf("invalid hatchery tart configuration: no tart-api endpoint"))
	}
	for _, e := range hconfig.Endpoints {
		u, err := url.Parse(e.URL)
		if err != nil || u.Scheme != "https" || u.Host == "" {
			return sdk.WithStack(fmt.Errorf("invalid hatchery tart configuration: endpoint url %q is not an https URL", e.URL))
		}
		if _, err := parseFingerprint(e.CertFingerprint); err != nil {
			return sdk.WithStack(fmt.Errorf("invalid hatchery tart configuration: endpoint %s: %v", e.URL, err))
		}
		if e.Audience == "" {
			return sdk.WithStack(fmt.Errorf("invalid hatchery tart configuration: endpoint %s has no audience", e.URL))
		}
	}

	// The flavors are checked as the hatchery uses them, defaults included
	hconfig.applyDefaults()
	for i, f := range hconfig.Flavors {
		if f.Name == "" || f.CPU <= 0 || f.MemoryMiB <= 0 {
			return sdk.WithStack(fmt.Errorf("invalid flavor %q: a flavor needs a name, cpu and memoryMiB", f.Name))
		}
		for _, other := range hconfig.Flavors[:i] {
			if strings.EqualFold(other.Name, f.Name) {
				return sdk.WithStack(fmt.Errorf("flavor %q is declared twice", f.Name))
			}
		}
	}
	if hconfig.flavor(hconfig.DefaultFlavor) == nil {
		return sdk.WithStack(fmt.Errorf("defaultFlavor %q is not among the flavors %s", hconfig.DefaultFlavor, hconfig.flavorNames()))
	}

	return nil
}

// Signin only signs in on the v2 API
func (h *HatcheryTart) Signin(ctx context.Context, clientConfig cdsclient.ServiceConfig, srvConfig interface{}) error {
	return h.Common.SigninV2(ctx, clientConfig, srvConfig)
}

// Start inits client and routines for hatchery
func (h *HatcheryTart) Start(ctx context.Context) error {
	return hatchery.Create(ctx, h)
}

// Serve start the hatchery server
func (h *HatcheryTart) Serve(ctx context.Context) error {
	// Through the router, like the other /mon routes, so that each call is logged
	h.Router.Handle("/mon/tart-api", nil, h.Router.GET(h.getTartAPIStatusHandler, service.OverrideAuth(service.NoAuthMiddleware)))
	return h.CommonServe(ctx, h)
}

// Configuration returns Hatchery CommonConfiguration
func (h *HatcheryTart) Configuration() service.HatcheryCommonConfiguration {
	return h.Config.HatcheryCommonConfiguration
}

// ModelType returns type of hatchery
func (h *HatcheryTart) ModelType() string {
	return sdk.WorkerModelTypeVM
}

// WorkerModelsEnabled returns no v1 worker model: the hatchery is v2 only
func (h *HatcheryTart) WorkerModelsEnabled() ([]sdk.Model, error) {
	return nil, nil
}

// WorkerModelSecretList returns no secret: the hatchery is v2 only
func (h *HatcheryTart) WorkerModelSecretList(_ sdk.Model) (sdk.WorkerModelSecrets, error) {
	return nil, nil
}

// NeedRegistration returns false: v2 worker models are never registered
func (h *HatcheryTart) NeedRegistration(_ context.Context, _ *sdk.Model) bool {
	return false
}

// CanSpawn only accepts v2 vm models with an image, of an os/arch of the
// hatchery
func (h *HatcheryTart) CanSpawn(ctx context.Context, model sdk.WorkerStarterWorkerModel, jobID string, _ []sdk.Requirement) bool {
	ctx, end := telemetry.Span(ctx, "tart.CanSpawn")
	defer end()

	if model.ModelV2 == nil || model.ModelV2.Type != sdk.WorkerModelTypeVM {
		log.Warn(ctx, "CanSpawn> Job %s: only v2 vm worker models are supported", jobID)
		return false
	}
	if !slices.Contains(h.Config.OSArch, model.ModelV2.OSArch) {
		log.Warn(ctx, "CanSpawn> Job %s with worker model %s cannot be spawned. Got osarch %s and want %s", jobID, model.ModelV2.Name, model.ModelV2.OSArch, h.Config.OSArch)
		return false
	}
	if model.VMSpec.Image == "" {
		log.Warn(ctx, "CanSpawn> Job %s: worker model %s has no image", jobID, model.ModelV2.Name)
		return false
	}
	return true
}

// CanAllocateResources takes a job only when a Mac has room for one more VM.
// A Mac that does not answer has no room.
func (h *HatcheryTart) CanAllocateResources(ctx context.Context, _ sdk.WorkerStarterWorkerModel, jobID string, _ []sdk.Requirement) (bool, error) {
	for _, e := range h.endpoints {
		s, err := h.status(ctx, e)
		if err != nil {
			log.Warn(ctx, "CanAllocateResources> Job %s: %v", jobID, err)
			continue
		}
		if s.free() > 0 {
			return true, nil
		}
	}
	log.Info(ctx, "CanAllocateResources> Job %s: no Mac has room for one more VM", jobID)
	hatchery.RecordLimitReached(h, sdk.HatcheryLimitProvider)
	return false, nil
}

// ResourceCapacity reports the VM slots of each Mac that answers, named by its
// audience: a Mac is to tart what a docker engine is to swarm
func (h *HatcheryTart) ResourceCapacity(ctx context.Context) (hatchery.ResourceCapacity, error) {
	c := hatchery.ResourceCapacity{GroupedBy: sdk.HatcheryCapacityByEngine}
	for _, e := range h.endpoints {
		s, err := h.status(ctx, e)
		if err != nil {
			log.Warn(ctx, "ResourceCapacity> %v", err)
			continue
		}
		c.Groups = append(c.Groups, sdk.HatcheryCapacityGroup{
			Name:   e.audience,
			Max:    int64(s.MaxVMs),
			Counts: map[string]int64{sdk.HatcheryCapacityWorker: int64(s.RunningVMs)},
		})
	}
	return c, nil
}

// WorkersStarted returns the workers of the VMs of the hatchery on every Mac.
// VM names are worker names: tart-api scopes them by hatchery.
func (h *HatcheryTart) WorkersStarted(ctx context.Context) ([]string, error) {
	var names []string
	var errs []error
	for _, e := range h.endpoints {
		vms, err := h.listVMs(ctx, e)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		for _, vm := range vms {
			names = append(names, vm.Name)
		}
	}
	sort.Strings(names)
	if len(errs) > 0 {
		return names, fmt.Errorf("%w: %v", hatchery.ErrIncompleteWorkersStarted, errors.Join(errs...))
	}
	return names, nil
}

// workerFlavor returns the flavor of a worker: the job flavor, else the
// worker model flavor, else the default flavor. An unknown flavor falls back
// to the default flavor, and fallback is true.
func (c *HatcheryConfiguration) workerFlavor(model sdk.WorkerStarterWorkerModel, requirements []sdk.Requirement) (flavor FlavorConfig, requested string, fallback bool) {
	requested = model.GetFlavor(requirements, c.DefaultFlavor)
	if f := c.flavor(requested); f != nil {
		return *f, requested, false
	}
	return *c.flavor(c.DefaultFlavor), requested, true
}

// flavor returns the flavor of a name, case-insensitive, nil when unknown
func (c *HatcheryConfiguration) flavor(name string) *FlavorConfig {
	for i := range c.Flavors {
		if strings.EqualFold(c.Flavors[i].Name, name) {
			return &c.Flavors[i]
		}
	}
	return nil
}

func (c *HatcheryConfiguration) flavorNames() string {
	names := make([]string, 0, len(c.Flavors))
	for _, f := range c.Flavors {
		names = append(names, f.Name)
	}
	return strings.Join(names, ", ")
}

func (h *HatcheryTart) routines(ctx context.Context) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			h.GoRoutines.Exec(ctx, "killAwolWorkers", func(ctx context.Context) {
				if err := h.killAwolWorkers(ctx); err != nil {
					log.ErrorWithStackTrace(ctx, sdk.WrapError(err, "cannot delete awol workers"))
				}
			})
		case <-ctx.Done():
			if ctx.Err() != nil {
				log.Error(ctx, "Hatchery> Tart> Exiting routines")
			}
			return
		}
	}
}
