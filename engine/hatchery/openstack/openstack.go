package openstack

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	jwt "github.com/golang-jwt/jwt/v4"
	"github.com/gophercloud/gophercloud/openstack/compute/v2/images"
	"github.com/gophercloud/gophercloud/openstack/compute/v2/servers"
	"github.com/gorilla/mux"
	"github.com/rockbears/log"

	"github.com/ovh/cds/engine/api"
	hatcheryCommon "github.com/ovh/cds/engine/hatchery"
	"github.com/ovh/cds/engine/service"
	"github.com/ovh/cds/sdk"
	"github.com/ovh/cds/sdk/cdsclient"
	"github.com/ovh/cds/sdk/hatchery"
	"github.com/ovh/cds/sdk/slug"
	"github.com/ovh/cds/sdk/telemetry"
)

var (
	workersAlive map[string]int64

	ipsInfos = struct {
		mu  sync.RWMutex
		ips map[string]ipInfos
	}{
		mu:  sync.RWMutex{},
		ips: map[string]ipInfos{},
	}
)

var _ hatchery.InterfaceWithModels = new(HatcheryOpenstack)
var _ hatchery.InterfaceWithCustomBookDelay = new(HatcheryOpenstack)
var _ hatchery.InterfaceWithCapacity = new(HatcheryOpenstack)
var _ hatchery.InterfaceWithLimitsReached = new(HatcheryOpenstack)

const metadataRunJobID = "run_job_id"

// New instanciates a new Hatchery Openstack
func New() *HatcheryOpenstack {
	s := new(HatcheryOpenstack)
	s.GoRoutines = sdk.NewGoRoutines(context.Background())
	return s
}

// Init cdsclient config.
func (h *HatcheryOpenstack) Init(config interface{}) (cdsclient.ServiceConfig, error) {
	var cfg cdsclient.ServiceConfig
	sConfig, ok := config.(HatcheryConfiguration)
	if !ok {
		return cfg, sdk.WithStack(fmt.Errorf("invalid openstack hatchery configuration"))
	}
	h.Router = &api.Router{
		Mux:    mux.NewRouter(),
		Config: sConfig.HTTP,
	}
	cfg.Host = sConfig.API.HTTP.URL
	cfg.Token = sConfig.API.Token
	cfg.TokenV2 = sConfig.API.TokenV2
	cfg.InsecureSkipVerifyTLS = sConfig.API.HTTP.Insecure
	cfg.RequestSecondsTimeout = sConfig.API.RequestTimeout
	return cfg, nil
}

// ApplyConfiguration apply an object of type HatcheryConfiguration after checking it
func (h *HatcheryOpenstack) ApplyConfiguration(cfg interface{}) error {
	if err := h.CheckConfiguration(cfg); err != nil {
		return err
	}

	var ok bool
	h.Config, ok = cfg.(HatcheryConfiguration)
	if !ok {
		return fmt.Errorf("Invalid configuration")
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
	h.Common.Common.Region = h.Config.Provision.Region
	h.Common.Common.IgnoreJobWithNoRegion = h.Config.Provision.IgnoreJobWithNoRegion
	h.Common.Common.ModelType = h.ModelType()

	return nil
}

// Status returns sdk.MonitoringStatus, implements interface service.Service
func (h *HatcheryOpenstack) Status(ctx context.Context) *sdk.MonitoringStatus {
	m := h.NewMonitoringStatus()
	ws, err := h.WorkersStarted(ctx)
	if err != nil {
		ctx = log.ContextWithStackTrace(ctx, err)
		log.Warn(ctx, err.Error())
	}
	maxWorkerDisplay := fmt.Sprintf("%d", h.Config.Provision.MaxWorker)
	if h.Config.Provision.MaxWorker == 0 {
		maxWorkerDisplay = "unlimited"
	}
	m.AddLine(sdk.MonitoringStatusLine{Component: "Workers", Value: fmt.Sprintf("%d/%s", len(ws), maxWorkerDisplay), Status: sdk.MonitoringStatusOK})
	return m
}

// CheckConfiguration checks the validity of the configuration object
func (h *HatcheryOpenstack) CheckConfiguration(cfg interface{}) error {
	hconfig, ok := cfg.(HatcheryConfiguration)
	if !ok {
		return fmt.Errorf("Invalid hatchery openstack configuration")
	}

	if err := hconfig.Check(); err != nil {
		return fmt.Errorf("Invalid hatchery openstack configuration: %v", err)
	}

	if hconfig.Tenant == "" && hconfig.Domain == "" {
		return fmt.Errorf("One of Openstack-tenant (auth v2) or Openstack-domain (auth v3) is mandatory")
	}

	if hconfig.User == "" {
		return fmt.Errorf("Openstack-user is mandatory")
	}

	if hconfig.Address == "" {
		return fmt.Errorf("Openstack-auth-endpoint is mandatory")
	}

	if hconfig.Password == "" {
		return fmt.Errorf("Openstack-password is mandatory")
	}

	if hconfig.Region == "" {
		return fmt.Errorf("Openstack-region is mandatory")
	}

	if hconfig.IPRange != "" {
		ips, err := sdk.IPinRanges(context.Background(), hconfig.IPRange)
		if err != nil {
			return fmt.Errorf("flag or environment variable openstack-ip-range error: %s", err)
		}
		for _, ip := range ips {
			ipsInfos.ips[ip] = ipInfos{}
		}
	}

	if err := h.checkOverrideImagesUsername(hconfig.OverrideImagesUsername); err != nil {
		return fmt.Errorf("invalid image username override: %w", err)
	}

	if err := h.checkInjectSSHPublicKeys(hconfig.InjectSSHPublicKeys); err != nil {
		return fmt.Errorf("invalid inject SSH public keys: %w", err)
	}

	if err := h.checkOverrideImagesWorkerBasedir(hconfig.OverrideImagesWorkerBasedir); err != nil {
		return fmt.Errorf("invalid image worker basedir override: %w", err)
	}

	return nil
}

var (
	usernameRe = regexp.MustCompile("^[a-z_][a-z0-9_-]{0,31}$")
)

func (h *HatcheryOpenstack) checkOverrideImagesUsername(overrides []ImageUsernameOverride) error {
	for _, override := range overrides {
		if _, err := regexp.Compile(override.Image); err != nil {
			return fmt.Errorf("invalid image expression %q: %w", override.Image, err)
		}

		if !usernameRe.MatchString(override.Username) {
			return fmt.Errorf("invalid username %q: must match %s", override.Username, usernameRe.String())
		}
	}

	return nil
}

func (h *HatcheryOpenstack) checkOverrideImagesWorkerBasedir(overrides []ImageWorkerBasedirOverride) error {
	for _, override := range overrides {
		if _, err := regexp.Compile(override.Image); err != nil {
			return fmt.Errorf("invalid image expression %q: %w", override.Image, err)
		}

		if !strings.HasPrefix(override.Basedir, "/") {
			return fmt.Errorf("invalid basedir %q: must be an absolute path", override.Basedir)
		}
	}

	return nil
}

func (h *HatcheryOpenstack) checkInjectSSHPublicKeys(publicKeys []string) error {
	return hatcheryCommon.CheckInjectSSHPublicKeys(publicKeys)
}

func (h *HatcheryOpenstack) GetImageUsername(ctx context.Context, imageName string) string {
	for image, username := range h.imagesUsername {
		if image.MatchString(imageName) {
			return username
		}
	}
	return ""
}

func (h *HatcheryOpenstack) GetImageWorkerBasedir(ctx context.Context, imageName string) string {
	for image, basedir := range h.imagesWorkerBasedir {
		if image.MatchString(imageName) {
			log.Info(ctx, "GetImageWorkerBasedir> image %q matched override %q, using basedir %q", imageName, image.String(), basedir)
			return basedir
		}
	}
	log.Info(ctx, "GetImageWorkerBasedir> no worker basedir override matched image %q (%d override(s) configured)", imageName, len(h.imagesWorkerBasedir))
	return ""
}

func (h *HatcheryOpenstack) Signin(ctx context.Context, clientConfig cdsclient.ServiceConfig, srvConfig interface{}) error {
	if err := h.Common.Signin(ctx, clientConfig, srvConfig); err != nil {
		return err
	}
	if err := h.Common.SigninV2(ctx, clientConfig, srvConfig); err != nil {
		return err
	}
	return nil
}

// Start inits client and routines for hatchery
func (h *HatcheryOpenstack) Start(ctx context.Context) error {
	return hatchery.Create(ctx, h)
}

// Serve start the hatchery server
func (h *HatcheryOpenstack) Serve(ctx context.Context) error {
	return h.CommonServe(ctx, h)
}

// Configuration returns Hatchery CommonConfiguration
func (h *HatcheryOpenstack) Configuration() service.HatcheryCommonConfiguration {
	return h.Config.HatcheryCommonConfiguration
}

// ModelType returns type of hatchery
func (*HatcheryOpenstack) ModelType() string {
	return sdk.Openstack
}

// WorkerModelsEnabled returns Worker model enabled.
func (h *HatcheryOpenstack) WorkerModelsEnabled() ([]sdk.Model, error) {
	allModels, err := h.CDSClient().WorkerModelEnabledList()
	if err != nil {
		return nil, err
	}

	filteredModels := make([]sdk.Model, 0, len(allModels))
	for i := range allModels {
		if allModels[i].Type != sdk.Openstack {
			continue
		}

		flavorFromModel := allModels[i].ModelVirtualMachine.Flavor
		flavor := h.getFlavorName(flavorFromModel)

		// Required flavor should be available on target OpenStack project
		if _, err := h.flavor(flavor); err != nil {
			log.Debug(context.TODO(), "WorkerModelsEnabled> model %s/%s is not usable because flavor '%s' not found", allModels[i].Group.Name, allModels[i].Name, flavor)
			continue
		}

		filteredModels = append(filteredModels, allModels[i])
	}

	// Sort models by required CPUs, this will allows to starts job without defined model on the smallest flavor.
	sort.Slice(filteredModels, func(i, j int) bool {
		flavorIMapping := h.getFlavorName(filteredModels[i].ModelVirtualMachine.Flavor)
		flavorJMapping := h.getFlavorName(filteredModels[j].ModelVirtualMachine.Flavor)

		flavorI, _ := h.flavor(flavorIMapping)
		flavorJ, _ := h.flavor(flavorJMapping)

		// If same flavor sort by model name
		if flavorI.Name == flavorJ.Name {
			return filteredModels[i].Name < filteredModels[j].Name
		}

		// Models with the default flavor should be at the beginning of the list
		if flavorI.Name == h.Config.DefaultFlavor {
			return true
		}
		if flavorJ.Name == h.Config.DefaultFlavor {
			return false
		}

		return flavorI.VCPUs < flavorJ.VCPUs
	})

	return filteredModels, nil
}

// WorkerModelSecretList returns secret for given model.
func (h *HatcheryOpenstack) WorkerModelSecretList(m sdk.Model) (sdk.WorkerModelSecrets, error) {
	return h.CDSClient().WorkerModelSecretList(m.Group.Name, m.Name)
}

// CanSpawn return wether or not hatchery can spawn model
// requirements are not supported
func (h *HatcheryOpenstack) CanSpawn(ctx context.Context, model sdk.WorkerStarterWorkerModel, jobID string, requirements []sdk.Requirement) bool {
	ctx, end := telemetry.Span(ctx, "openstack.CanSpawn")
	defer end()

	for _, r := range requirements {
		if r.Type == sdk.ServiceRequirement || r.Type == sdk.MemoryRequirement || r.Type == sdk.HostnameRequirement {
			return false
		}
	}

	// Check required binaries according config if not model was set
	if len(h.Config.RequiredBinariesRequirement) > 0 && model.ModelV1 == nil && model.ModelV2 == nil {
		var binaries []string
		for _, r := range requirements {
			if r.Type == sdk.BinaryRequirement {
				binaries = append(binaries, r.Value)
			}
		}
		for _, r := range h.Config.RequiredBinariesRequirement {
			if !slices.ContainsFunc(binaries, func(b string) bool { return r == b }) {
				log.Debug(ctx, "CanSpawn> Job %s can't spawn because no model is defined and is missing %q binary requirement: %v", jobID, r, binaries)
				return false
			}
		}
	}

	return true
}

func (h *HatcheryOpenstack) CanAllocateResources(ctx context.Context, model sdk.WorkerStarterWorkerModel, jobID string, requirements []sdk.Requirement) (canSpawn bool, finalErr error) {
	flavorFromJob := model.GetFlavor(requirements, h.Config.DefaultFlavor)
	defer func() {
		log.Info(ctx, "CanAllocateResources> Job %s can spawn on the Hatchery: %t", jobID, canSpawn)
	}()

	flavor, err := h.flavor(h.getFlavorName(flavorFromJob))
	if err != nil {
		finalErr = err
		return
	}

	if err := h.checkSpawnLimits(ctx, flavor, model); err != nil {
		log.Debug(ctx, "CanAllocateResources> Job %s can't spawn because check limits returned and error: %v", jobID, err)
		return
	}

	canSpawn = true
	return
}

func (h *HatcheryOpenstack) ComputeBookDelay(ctx context.Context, model sdk.WorkerStarterWorkerModel) int64 {
	imageName := model.GetOpenstackImage()
	for image, delay := range h.imagesBookDelay {
		if image.MatchString(imageName) {
			log.Debug(ctx, "ComputeBookDelay> Found book delay override to %d for model with image %s", delay, imageName)
			return delay
		}
	}
	return 0
}

func (h *HatcheryOpenstack) main(ctx context.Context) {
	killAwolServersTick := time.NewTicker(30 * time.Second).C
	killErrorServersTick := time.NewTicker(60 * time.Second).C
	killDisabledWorkersTick := time.NewTicker(60 * time.Second).C

	for {
		select {
		case <-killAwolServersTick:
			h.killAwolServers(ctx)
		case <-killErrorServersTick:
			h.killErrorServers(ctx)
		case <-killDisabledWorkersTick:
			h.killDisabledWorkers()
		case <-ctx.Done():
			if ctx.Err() != nil {
				log.Error(ctx, "Hatchery> openstack> Exiting routines")
			}
			return
		}
	}
}

func (h *HatcheryOpenstack) killAwolServers(ctx context.Context) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	workers, err := h.WorkerList(ctx)
	now := time.Now().Unix()
	if err != nil {
		log.Warn(ctx, "killAwolServers> Cannot fetch worker list: %s", err)
		return
	}

	for _, s := range h.getServers(ctx) {
		log.Debug(ctx, "killAwolServers> Checking %s %v", s.Name, s.Metadata)
		workerName, isWorker := s.Metadata["worker"]
		// if the vm is in BUILD state since > 15 min, we delete it
		if s.Status == "BUILD" {
			if isWorker && time.Since(s.Created) > 15*time.Minute {
				log.Warn(ctx, "killAwolServers> Deleting server %s status: %s last update: %s", s.Name, s.Status, time.Since(s.Updated))
				if err := h.deleteServer(ctx, s); err != nil {
					log.Error(ctx, "killAwolServers> Error while deleting server %s not created status: %s last update: %s", s.Name, s.Status, time.Since(s.Updated))
				}
			}
			continue
		}

		var inWorkersList bool
		for _, w := range workers {
			if _, ok := workersAlive[w.GetName()]; !ok {
				log.Debug(ctx, "killAwolServers> add %s to map workersAlive", w.GetName())
				workersAlive[w.GetName()] = now
			}

			if w.GetName() == s.Name {
				inWorkersList = true
				workersAlive[w.GetName()] = now
				break
			}
		}

		workerHatcheryName, _ := s.Metadata["hatchery_name"]
		registerOnly, _ := s.Metadata["register_only"]
		workerModelPath, _ := s.Metadata["worker_model_path"]
		workerModelNameLastModified, _ := s.Metadata["worker_model_last_modified"]
		model, _ := s.Metadata["model"]
		flavor, _ := s.Metadata["flavor"]

		var toDeleteKilled bool
		if isWorker {
			if _, wasAlive := workersAlive[workerName]; wasAlive {
				if !inWorkersList {
					toDeleteKilled = true
					log.Debug(ctx, "killAwolServers> %s toDeleteKilled --> true", workerName)
					delete(workersAlive, workerName)
				}
			}
		}

		// Delete workers, if not identified by CDS API
		// Wait for 10 minutes, to avoid killing worker babies
		log.Debug(ctx, "killAwolServers> server %s status: %s last update: %s toDeleteKilled:%t inWorkersList:%t", s.Name, s.Status, time.Since(s.Updated), toDeleteKilled, inWorkersList)
		if isWorker && (workerHatcheryName == "" || workerHatcheryName == h.Name()) &&
			(s.Status == "SHUTOFF" || toDeleteKilled || (!inWorkersList && time.Since(s.Updated) > 10*time.Minute)) {

			// if it's was a worker model for registration
			// check if we need to create a new openstack image from it
			// by comparing userDateLastModified from worker model
			if !h.Config.DisableCreateImage && s.Status == "SHUTOFF" && registerOnly == "true" {
				h.killAwolServersComputeImage(ctx, workerModelPath, workerModelNameLastModified, s.ID, model, flavor)
			}

			log.Debug(ctx, "killAwolServers> Deleting server %s status: %s last update: %s registerOnly:%s toDeleteKilled:%t inWorkersList:%t", s.Name, s.Status, time.Since(s.Updated), registerOnly, toDeleteKilled, inWorkersList)
			_ = h.deleteServer(ctx, s)
		}
	}
	// then clean workersAlive map
	toDelete := []string{}
	for workerName, t := range workersAlive {
		if t != now {
			toDelete = append(toDelete, workerName)
		}
	}
	for _, workerName := range toDelete {
		delete(workersAlive, workerName)
	}
	log.Debug(ctx, "killAwolServers> workersAlive: %+v", workersAlive)
}

func (h *HatcheryOpenstack) killAwolServersComputeImage(ctx context.Context, workerModelPath, workerModelNameLastModified, serverID, model, flavor string) {
	oldImagesID := []string{}
	for _, img := range h.getImages(ctx) {
		if w := img.Metadata["worker_model_path"]; w == workerModelPath {
			oldImagesID = append(oldImagesID, img.ID)
			if d, ok := img.Metadata["worker_model_last_modified"]; ok && d.(string) == workerModelNameLastModified {
				// no need to recreate an image
				return
			}
		}
	}

	log.Info(ctx, "killAwolServersComputeImage> create image before deleting server")
	imageID, err := servers.CreateImage(h.openstackClient, serverID, servers.CreateImageOpts{
		Name: "cds_image_" + slug.Convert(workerModelPath),
		Metadata: map[string]string{
			"worker_model_path":          workerModelPath,
			"model":                      model,
			"flavor":                     flavor,
			"created_by":                 "cdsHatchery_" + h.Name(),
			"worker_model_last_modified": workerModelNameLastModified,
		},
	}).ExtractImageID()
	if err != nil {
		log.Error(ctx, "killAwolServersComputeImage> error on create image for worker model %s: %s", workerModelPath, err)
	} else {
		log.Info(ctx, "killAwolServersComputeImage> image %s created for worker model %s - waiting %ds for saving created img...", imageID, workerModelPath, h.Config.CreateImageTimeout)

		startTime := time.Now().Unix()
		var newImageIsActive bool
		for time.Now().Unix()-startTime < int64(h.Config.CreateImageTimeout) {
			newImage, err := images.Get(h.openstackClient, imageID).Extract()
			if err != nil {
				log.Error(ctx, "killAwolServersComputeImage> error on get new image %s for worker model %s: %s", imageID, workerModelPath, err)
			}
			if newImage.Status == "ACTIVE" {
				// new image is created, end wait
				log.Info(ctx, "killAwolServersComputeImage> image %s created for worker model %s is active", imageID, workerModelPath)
				newImageIsActive = true
				break
			}
			time.Sleep(15 * time.Second)
		}

		if !newImageIsActive {
			log.Info(ctx, "killAwolServersComputeImage> timeout while creating new image. Deleting new image for %s with ID %s", workerModelPath, imageID)
			if err := images.Delete(h.openstackClient, imageID).ExtractErr(); err != nil {
				log.Error(ctx, "killAwolServersComputeImage> error while deleting new image %s", imageID)
			}
		}

		for _, oldImageID := range oldImagesID {
			log.Info(ctx, "killAwolServersComputeImage> deleting old image for %s with ID %s", workerModelPath, oldImageID)
			if err := images.Delete(h.openstackClient, oldImageID).ExtractErr(); err != nil {
				log.Error(ctx, "killAwolServersComputeImage> error while deleting old image %s", oldImageID)
			}
		}

		if err := h.refreshImagesCache(ctx); err != nil {
			log.ErrorWithStackTrace(ctx, err)
		}
	}
}

func (h *HatcheryOpenstack) killErrorServers(ctx context.Context) {
	for _, s := range h.getServers(ctx) {
		//Remove server without IP Address
		if s.Status == "ACTIVE" {
			if len(s.Addresses) == 0 && time.Since(s.Updated) > 10*time.Minute {
				log.Info(ctx, "killErrorServers> len(s.Addresses):%d s.Updated: %v", len(s.Addresses), time.Since(s.Updated))
				_ = h.deleteServer(ctx, s)
			}
		}

		//Remove Error server
		if s.Status == "ERROR" {
			log.Warn(ctx, "killErrorServers> deleting server %s in ERROR: fault_code=%d fault=%q", s.Name, s.Fault.Code, s.Fault.Message)
			hatchery.SendJobEndReason(ctx, h, s.Metadata[metadataRunJobID], sdk.V2JobResourceEndReasonError)
			_ = h.deleteServer(ctx, s)
		}
	}
}

func (h *HatcheryOpenstack) killDisabledWorkers() {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	workerPoolDisabled, err := hatchery.WorkerPool(ctx, h, sdk.StatusDisabled)
	if err != nil {
		log.Error(ctx, "killDisabledWorkers> Pool> Error: %v", err)
		return
	}

	srvs := h.getServers(ctx)

	for _, w := range workerPoolDisabled {
		for _, s := range srvs {
			if s.Name == w.GetName() {
				log.Info(ctx, "killDisabledWorkers> killDisabledWorkers %v", s.Name)
				_ = h.deleteServer(ctx, s)
				break
			}
		}
	}
}

func (h *HatcheryOpenstack) deleteServer(ctx context.Context, s servers.Server) error {
	log.Info(ctx, "Deleting worker %s", s.Name)

	// If its a worker "register", check registration before deleting it
	if strings.HasPrefix(s.Name, "register-") {
		modelPath := s.Metadata["worker_model_path"]
		//Send registering logs....
		consoleLog, err := h.getConsoleLog(s)
		if err != nil {
			log.Error(ctx, "killAndRemove> unable to get console log from registering server %s: %v", s.Name, err)
		}
		if err := hatchery.CheckWorkerModelRegister(ctx, h, modelPath); err != nil {
			var spawnErr = sdk.SpawnErrorForm{
				Error: err.Error(),
				Logs:  []byte(consoleLog),
			}
			tuple := strings.SplitN(modelPath, "/", 2)
			if err := h.CDSClient().WorkerModelSpawnError(tuple[0], tuple[1], spawnErr); err != nil {
				log.Error(ctx, "CheckWorkerModelRegister> error on call client.WorkerModelSpawnError on worker model %s for register: %s", modelPath, spawnErr)
			}
		}
	}

	r := servers.Delete(h.openstackClient, s.ID)
	if err := r.ExtractErr(); err != nil {
		log.Warn(ctx, "deleteServer> Cannot delete worker %s: %s", s.Name, err)
		return err
	}
	return nil
}

// A server of a flavor the hatchery does not know still counts in its group, without its size.
func (h *HatcheryOpenstack) ResourceCapacity(ctx context.Context) (hatchery.ResourceCapacity, error) {
	c := hatchery.ResourceCapacity{MaxVCPU: int64(h.Config.MaxCPUs), GroupedBy: sdk.HatcheryCapacityByFlavor}
	groups := map[string]*sdk.HatcheryCapacityGroup{}
	for _, s := range h.getServers(ctx) {
		name := s.Metadata["flavor"]
		g, ok := groups[name]
		if !ok {
			g = &sdk.HatcheryCapacityGroup{Name: name, Counts: map[string]int64{}}
			groups[name] = g
		}
		if s.Status == "ERROR" {
			g.Counts[sdk.HatcheryCapacityError]++
		} else {
			g.Counts[sdk.HatcheryCapacityWorker]++
		}
		flavor, err := h.flavor(name)
		if err != nil {
			continue
		}
		g.VCPU += int64(flavor.VCPUs)
		g.Memory += int64(flavor.RAM) * 1024 * 1024
		c.VCPU += int64(flavor.VCPUs)
		c.Memory += int64(flavor.RAM) * 1024 * 1024
	}
	for _, g := range groups {
		c.Groups = append(c.Groups, *g)
	}
	sort.Slice(c.Groups, func(i, j int) bool { return c.Groups[i].Name < c.Groups[j].Name })
	return c, nil
}

// WorkersStarted returns the number of instances started but
// not necessarily register on CDS yet
func (h *HatcheryOpenstack) WorkersStarted(ctx context.Context) ([]string, error) {
	srvs := h.getServers(ctx)
	res := make([]string, len(srvs))
	for i, s := range srvs {
		res[i] = s.Metadata["worker"]
	}
	return res, nil
}

// NeedRegistration return true if worker model need regsitration
func (h *HatcheryOpenstack) NeedRegistration(ctx context.Context, m *sdk.Model) bool {
	if m.NeedRegistration {
		log.Debug(ctx, "NeedRegistration> true as worker model %s model.NeedRegistration=true", m.Name)
		return true
	}
	for _, img := range h.getImages(ctx) {
		if w := img.Metadata["worker_model_path"]; w == m.Group.Name+"/"+m.Name {
			if d, ok := img.Metadata["worker_model_last_modified"]; ok {
				if fmt.Sprintf("%d", m.UserLastModified.Unix()) == d.(string) {
					log.Debug(ctx, "NeedRegistration> false. An image is already available for this worker model %s workerModel.UserLastModified", m.Name)
					return false
				}
			}
		}
	}
	log.Debug(ctx, "NeedRegistration> true. No existing image found for this worker model %s", m.Name)
	return true
}
