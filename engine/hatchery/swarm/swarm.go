package swarm

import (
	"bytes"
	"crypto/tls"
	"errors"
	"fmt"
	"html/template"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/docker/docker/api/types/container"
	"github.com/docker/go-connections/tlsconfig"
	docker "github.com/moby/moby/client"
	"github.com/rockbears/log"
	"golang.org/x/net/context"

	"github.com/ovh/cds/engine/service"
	"github.com/ovh/cds/sdk"
	"github.com/ovh/cds/sdk/cdsclient"
	"github.com/ovh/cds/sdk/hatchery"
	cdslog "github.com/ovh/cds/sdk/log"
	"github.com/ovh/cds/sdk/telemetry"
)

// New instanciates a new Hatchery Swarm
func New() *HatcherySwarm {
	s := new(HatcherySwarm)
	s.GoRoutines = sdk.NewGoRoutines(context.Background())
	return s
}

var _ hatchery.InterfaceWithModels = new(HatcherySwarm)
var _ hatchery.InterfaceWithCapacity = new(HatcherySwarm)
var _ hatchery.InterfaceWithLimitsReached = new(HatcherySwarm)

func (h *HatcherySwarm) Signin(ctx context.Context, clientConfig cdsclient.ServiceConfig, srvConfig interface{}) error {
	if err := h.Common.Signin(ctx, clientConfig, srvConfig); err != nil {
		return err
	}
	if err := h.Common.SigninV2(ctx, clientConfig, srvConfig); err != nil {
		return err
	}
	return nil
}

// InitHatchery connect the hatchery to the docker api
func (h *HatcherySwarm) InitHatchery(ctx context.Context) error {
	if err := h.Common.Init(ctx, h); err != nil {
		return err
	}

	if len(h.Config.OSArch) == 0 {
		h.Config.OSArch = []string{"linux/amd64"}
	}

	h.dockerClients = map[string]*dockerClient{}

	if len(h.Config.DockerEngines) == 0 {
		d, errc := docker.NewClientWithOpts(docker.FromEnv)
		if errc != nil {
			log.Error(ctx, "hatchery> swarm> Please export docker client env variables DOCKER_HOST, DOCKER_TLS_VERIFY, DOCKER_CERT_PATH")
			log.Error(ctx, "hatchery> swarm> unable to connect to a docker client:%s", errc)
			return errc
		}
		ctxDocker, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, errPing := d.Ping(ctxDocker); errPing != nil {
			log.Error(ctx, "hatchery> swarm> unable to ping docker host:%s", errPing)
			return errPing
		}
		h.dockerClients["default"] = &dockerClient{
			Client:        *d,
			MaxContainers: h.Config.MaxContainers,
			name:          "default",
		}
		log.Info(ctx, "hatchery> swarm> connected to default docker engine")

	} else {
		var nbReachableEngines int
		for hostName, cfg := range h.Config.DockerEngines {
			log.Info(ctx, "hatchery> swarm> connecting to %s: %s", hostName, cfg.Host)
			httpClient := new(http.Client)
			// max time for a docker pull, but for most of docker request, there is a request with
			// a lower timeout, using context.WithTimeout
			httpClient.Timeout = 10 * time.Minute
			var tlsc *tls.Config
			if cfg.CertPath != "" {
				options := tlsconfig.Options{
					CAFile:             filepath.Join(cfg.CertPath, "ca.pem"),
					CertFile:           filepath.Join(cfg.CertPath, "cert.pem"),
					KeyFile:            filepath.Join(cfg.CertPath, "key.pem"),
					InsecureSkipVerify: cfg.InsecureSkipTLSVerify,
				}
				var err error
				tlsc, err = tlsconfig.Client(options)
				if err != nil {
					log.Error(ctx, "hatchery> swarm> docker client error (CertPath=%s): %v", cfg.CertPath, err)
					continue
				}
			} else if cfg.TLSCAPEM != "" && cfg.TLSCERTPEM != "" && cfg.TLSKEYPEM != "" {
				tempDir, err := os.MkdirTemp("", "cert-"+hostName)
				if err != nil {
					log.Error(ctx, "hatchery> swarm> docker client error: unable to create temp dir: %v", err)
					continue
				}
				if err := os.WriteFile(filepath.Join(tempDir, "ca.pem"), []byte(cfg.TLSCAPEM), os.FileMode(0600)); err != nil {
					log.Error(ctx, "hatchery> swarm> docker client error: unable to create ca.pem: %v", err)
					continue
				}
				if err := os.WriteFile(filepath.Join(tempDir, "cert.pem"), []byte(cfg.TLSCERTPEM), os.FileMode(0600)); err != nil {
					log.Error(ctx, "hatchery> swarm> docker client error: unable to create cert.pem: %v", err)
					continue
				}
				if err := os.WriteFile(filepath.Join(tempDir, "key.pem"), []byte(cfg.TLSKEYPEM), os.FileMode(0600)); err != nil {
					log.Error(ctx, "hatchery> swarm> docker client error: unable to create key.pem:  %v", err)
					continue
				}
				options := tlsconfig.Options{
					CAFile:             filepath.Join(tempDir, "ca.pem"),
					CertFile:           filepath.Join(tempDir, "cert.pem"),
					KeyFile:            filepath.Join(tempDir, "key.pem"),
					InsecureSkipVerify: cfg.InsecureSkipTLSVerify,
				}
				tlsc, err = tlsconfig.Client(options)
				if err != nil {
					log.Error(ctx, "hatchery> swarm> docker client error: unable to set tlsconfig: %v", err)
					continue
				}
			}

			if tlsc != nil {
				httpClient.Transport = &http.Transport{
					DialContext: (&net.Dialer{
						Timeout:   30 * time.Second,
						KeepAlive: 0 * time.Second,
						DualStack: true,
					}).DialContext,
					MaxIdleConns:          100,
					IdleConnTimeout:       20 * time.Second,
					TLSHandshakeTimeout:   10 * time.Second,
					ExpectContinueTimeout: 1 * time.Second,
					ResponseHeaderTimeout: 30 * time.Second,
					TLSClientConfig:       tlsc,
				}
			} else {
				httpClient.Transport = &http.Transport{
					DialContext: (&net.Dialer{
						Timeout:   30 * time.Second,
						KeepAlive: 0 * time.Second,
						DualStack: true,
					}).DialContext,
					MaxIdleConns:          100,
					IdleConnTimeout:       20 * time.Second,
					TLSHandshakeTimeout:   10 * time.Second,
					ExpectContinueTimeout: 1 * time.Second,
					ResponseHeaderTimeout: 30 * time.Second,
				}
			}

			var opts = []docker.Opt{docker.WithHost(cfg.Host), docker.WithVersion(cfg.APIVersion)}
			if !strings.HasPrefix(cfg.Host, "unix:///") {
				opts = append(opts, docker.WithHTTPClient(httpClient))
			}

			d, errc := docker.NewClientWithOpts(opts...)
			if errc != nil {
				log.Error(ctx, "hatchery> swarm> unable to connect to a docker client:%s for host %s (%s)", hostName, cfg.Host, errc)
				continue
			}
			ctxDocker, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			_, errPing := d.Ping(ctxDocker)
			cancel()
			if errPing != nil {
				// The engine is kept: it is skipped while unreachable and used again once it answers.
				log.Error(ctx, "hatchery> swarm> unable to ping docker host %s: %s", hostName, errPing)
			} else {
				nbReachableEngines++
				log.Info(ctx, "hatchery> swarm> connected to %s (%s)", hostName, cfg.Host)
			}

			h.dockerClients[hostName] = &dockerClient{
				Client:        *d,
				MaxContainers: cfg.MaxContainers,
				name:          hostName,
			}
		}
		if nbReachableEngines == 0 {
			log.Error(ctx, "hatchery> swarm> no docker host available. Please check errors")
			return fmt.Errorf("no docker engine available")
		}
	}

	h.refreshDrainedEngines(ctx)

	h.GoRoutines.Run(ctx, "swarm", func(ctx context.Context) {
		h.routines(ctx)
	})

	return nil
}

// SpawnWorker start a new docker container
func (h *HatcherySwarm) SpawnWorker(ctx context.Context, spawnArgs hatchery.SpawnArguments) error {
	ctx, end := telemetry.Span(ctx, "swarm.SpawnWorker")
	defer end()

	if sdk.IsJobIDForRegister(spawnArgs.JobID) && !spawnArgs.RegisterOnly {
		return sdk.WithStack(fmt.Errorf("unable to spawn worker, no Job ID and no Register"))
	}

	telemetry.Current(ctx, telemetry.Tag(telemetry.TagWorker, spawnArgs.WorkerName), telemetry.Tag(telemetry.TagWorkflowNodeJobRun, spawnArgs.JobID))
	log.Debug(ctx, "hatchery> swarm> SpawnWorker> Spawning worker %s", spawnArgs.WorkerName)

	needed := 1 + len(spawnArgs.Services)
	if !sdk.IsJobIDForRegister(spawnArgs.JobID) {
		needed = containersNeeded(spawnArgs.Requirements) + len(spawnArgs.Services)
	}
	if h.exceedsEveryEngine(needed) {
		return spawnError(fmt.Errorf("no docker engine can hold %d containers", needed), "the job needs %d containers with its services, more than any docker engine can hold", needed)
	}

	// Choose a dockerEngine
	var dockerClient *dockerClient
	var foundDockerClient, enginesFull bool

	//  To choose a docker client by the number of containers
	fillrate := float64(-1)

	_, next := telemetry.Span(ctx, "swarm.chooseDockerEngine")
	var listErr error
	// Concurrent spawns would all see the same counts before any of them creates its containers.
	h.engineChoice.Lock()
	for dname, dclient := range h.dockerClients {
		if !dclient.available() {
			log.Debug(ctx, "hatchery> swarm> SpawnWorker> docker engine %s is drained or paused", dname)
			continue
		}
		containers, err := h.getContainers(ctx, dclient, container.ListOptions{All: true})
		if err != nil {
			log.Error(ctx, "hatchery> swarm> SpawnWorker> %v", err)
			listErr = err
			continue
		}

		nbContainersFromHatchery := len(containers) + dclient.reserved

		// If client has enough space to start the containers
		if nbContainersFromHatchery+needed <= dclient.MaxContainers {
			clientFillRate := float64(nbContainersFromHatchery) / float64(dclient.MaxContainers)
			if fillrate > clientFillRate || fillrate == -1 {
				fillrate = clientFillRate
				dockerClient = dclient
				foundDockerClient = true
			}
			if fillrate == 0 {
				break
			}
		} else {
			enginesFull = true
		}
	}
	if foundDockerClient {
		dockerClient.reserved += needed
	}
	h.engineChoice.Unlock()
	next()

	if !foundDockerClient {
		if enginesFull {
			hatchery.RecordLimitReached(h, sdk.HatcheryLimitContainers)
		}
		if listErr == nil {
			listErr = fmt.Errorf("unable to found suitable docker engine")
		}
		if engineUnresponsive(listErr) {
			return spawnError(listErr, "no docker engine available")
		}
		// Full, paused or drained engines say nothing of the job: it is released without counting as a failed attempt.
		return sdk.NewErrorWithStack(listErr, sdk.Error{ID: sdk.ErrServiceUnavailable.ID, Status: sdk.ErrServiceUnavailable.Status, Message: "no docker engine available"})
	}
	// Once SpawnWorker returns, its containers are listed.
	defer func() {
		h.engineChoice.Lock()
		dockerClient.reserved -= needed
		h.engineChoice.Unlock()
	}()

	//Memory for the worker
	memory := int64(h.Config.DefaultMemory)

	if spawnArgs.Model.Memory != 0 {
		memory = spawnArgs.Model.Memory
	}

	var network, networkAlias string
	services := []string{}

	if !sdk.IsJobIDForRegister(spawnArgs.JobID) {
		for _, r := range spawnArgs.Requirements {
			if r.Type == sdk.MemoryRequirement {
				var err error
				memory, err = strconv.ParseInt(r.Value, 10, 64)
				if err != nil {
					log.Warn(ctx, "hatchery> swarm> SpawnWorker>Unable to parse memory requirement %d :%v", memory, err)
					return spawnError(err, "invalid memory requirement %q", r.Value)
				}
			} else if r.Type == sdk.ServiceRequirement {
				//Create a network if not already created
				if network == "" {
					network = spawnArgs.WorkerName + "-net"
					networkAlias = "worker"
					if err := h.createNetwork(ctx, dockerClient, network); err != nil {
						log.Warn(ctx, "hatchery> swarm> SpawnWorker> Unable to create network %s on %s for jobID %d : %v", network, dockerClient.name, spawnArgs.JobID, err)
						next()
						return err
					}
				}
				//name= <alias> => the name of the host put in /etc/hosts of the worker
				//value= "postgres:latest env_1=blabla env_2=blabla" => we can add env variables in requirement name
				img, envm := hatchery.ParseRequirementModel(r.Value)

				serviceMemory := int64(1024)
				if sm, ok := envm["CDS_SERVICE_MEMORY"]; ok {
					i, err := strconv.ParseUint(sm, 10, 32)
					if err != nil {
						log.Warn(ctx, "SpawnWorker> Unable to parse service option CDS_SERVICE_MEMORY=%s : %s", sm, err)
					} else {
						// too low values are checked in HatcherySwarm.createAndStartContainer() below
						serviceMemory = int64(i)
					}
				}
				serviceMemorySwap := int64(-1)
				if h.Config.DisableMemorySwap {
					serviceMemorySwap = 0
				}

				var cmdArgs []string
				if sa, ok := envm["CDS_SERVICE_ARGS"]; ok {
					cmdArgs = hatchery.ParseArgs(sa)
				}
				if cmdArgs == nil {
					cmdArgs = []string{}
				}

				env := make([]string, 0, len(envm))
				for key, val := range envm {
					env = append(env, key+"="+val)
				}

				serviceName := r.Name + "-" + spawnArgs.WorkerName

				//labels are used to make container cleanup easier. We "link" the service to its worker this way.
				labels := map[string]string{
					LabelServiceName: serviceName,
					LabelHatchery:    h.Config.Name,
					LabelJobID:       spawnArgs.JobID,
				}

				if spawnArgs.JobID != "0" {
					labels[hatchery.LabelServiceProjectKey] = spawnArgs.ProjectKey
					labels[hatchery.LabelServiceWorkflowName] = spawnArgs.WorkflowName
					labels[hatchery.LabelServiceWorkflowID] = fmt.Sprintf("%d", spawnArgs.WorkflowID)
					labels[hatchery.LabelServiceRunID] = spawnArgs.RunID
					labels[hatchery.LabelServiceNodeRunID] = fmt.Sprintf("%d", spawnArgs.NodeRunID)
					labels[hatchery.LabelServiceNodeRunName] = spawnArgs.NodeRunName
					labels[hatchery.LabelServiceJobName] = spawnArgs.JobName
					labels[hatchery.LabelServiceJobID] = spawnArgs.JobID
					labels[hatchery.LabelServiceID] = fmt.Sprintf("%d", r.ID)
					labels[hatchery.LabelServiceReqName] = r.Name
					labels[hatchery.LabelServiceVersion] = hatchery.ValueLabelServiceVersion1
					labels[hatchery.LabelServiceWorker] = spawnArgs.WorkerName
				}

				//Start the services
				args := containerArgs{
					name:         serviceName,
					image:        img,
					network:      network,
					networkAlias: r.Name,
					cmd:          cmdArgs,
					env:          env,
					labels:       labels,
					memory:       serviceMemory,
					memorySwap:   serviceMemorySwap,
					entryPoint:   nil,
				}

				if err := h.createAndStartContainer(ctx, dockerClient, args, spawnArgs); err != nil {
					log.Warn(sdk.ContextWithStacktrace(ctx, err), "unable to start required container on %s: %s", dockerClient.name, err)
					return err
				}
				services = append(services, serviceName)
			}
		}
	}

	// Create services V2
	for sName, service := range spawnArgs.Services {
		//Create a network if not already created
		if network == "" {
			network = spawnArgs.WorkerName + "-net"
			networkAlias = "worker"
			if err := h.createNetwork(ctx, dockerClient, network); err != nil {
				log.Warn(ctx, "hatchery> swarm> SpawnWorker> Unable to create network %s on %s for jobID %d : %v", network, dockerClient.name, spawnArgs.JobID, err)
				next()
				return err
			}
		}

		serviceName, err := h.SpawnWorkerService(ctx, dockerClient, spawnArgs, sName, service, network)
		if err != nil {
			return err
		}
		services = append(services, serviceName)
	}

	var cmd = spawnArgs.Model.GetCmd()
	if spawnArgs.RegisterOnly {
		cmd += " register"
		memory = hatchery.MemoryRegisterContainer
		if h.Config.RegisterMemory > 0 {
			memory = int64(h.Config.RegisterMemory)
		}
	}

	// labels are used to make container cleanup easier
	labels := map[string]string{
		LabelWorkerModelPath:    spawnArgs.Model.GetFullPath(),
		LabelWorkerName:         spawnArgs.WorkerName,
		LabelWorkerRequirements: strings.Join(services, ","),
		LabelHatchery:           h.Config.Name,
		LabelJobID:              spawnArgs.JobID,
	}

	workerConfig := h.GenerateWorkerConfig(ctx, h, spawnArgs)
	udataParam := struct {
		API string
	}{
		API: workerConfig.APIEndpoint,
	}

	tmpl, errt := template.New("cmd").Parse(cmd)
	if errt != nil {
		return errt
	}
	var buffer bytes.Buffer
	if errTmpl := tmpl.Execute(&buffer, udataParam); errTmpl != nil {
		return errTmpl
	}
	cmds := strings.Fields(spawnArgs.Model.GetShell())
	cmds = append(cmds, buffer.String())

	// copy envs to avoid data race
	modelEnvs := make(map[string]string, len(spawnArgs.Model.GetDockerEnvs()))
	for k, v := range spawnArgs.Model.GetDockerEnvs() {
		modelEnvs[k] = v
	}

	envsWm := workerConfig.InjectEnvVars
	envsWm["CDS_MODEL_MEMORY"] = fmt.Sprintf("%d", memory)
	envsWm["CDS_CONFIG"] = workerConfig.EncodeBase64()

	for envName, envValue := range modelEnvs {
		envsWm[envName] = envValue
	}

	envs := make([]string, len(envsWm))
	i := 0
	for envName, envValue := range envsWm {
		envs[i] = envName + "=" + envValue
		i++
	}

	args := containerArgs{
		name:         spawnArgs.WorkerName,
		image:        spawnArgs.Model.GetDockerImage(),
		network:      network,
		networkAlias: networkAlias,
		cmd:          cmds,
		labels:       labels,
		memory:       memory,
		cpu:          h.Config.DefaultCPU,
		entryPoint:   []string{},
		env:          envs,
	}

	//start the worker
	if err := h.createAndStartContainer(ctx, dockerClient, args, spawnArgs); err != nil {
		log.Warn(sdk.ContextWithStacktrace(ctx, err), "unable to start container %s on %s with image %s err:%v", args.name, dockerClient.name, spawnArgs.Model.GetDockerImage(), err)
		return err
	}

	hatchery.SendJobAllocation(ctx, h, spawnArgs, containerAllocation(memory, h.Config.DefaultCPU, dockerClient.name))
	return nil
}

// v2
func (h *HatcherySwarm) SpawnWorkerService(ctx context.Context, dockerClient *dockerClient, spawnArgs hatchery.SpawnArguments, sName string, service sdk.V2JobService, network string) (string, error) {
	serviceMemory := int64(1024)
	if sm, ok := service.Env["CDS_SERVICE_MEMORY"]; ok {
		i, err := strconv.ParseUint(sm, 10, 32)
		if err != nil {
			log.Warn(ctx, "SpawnWorker> Unable to parse service option CDS_SERVICE_MEMORY=%s : %s", sm, err)
		} else {
			// too low values are checked in HatcherySwarm.createAndStartContainer() below
			serviceMemory = int64(i)
		}
	}
	serviceMemorySwap := int64(-1)
	if h.Config.DisableMemorySwap {
		serviceMemorySwap = 0
	}

	var cmdArgs []string
	if sa, ok := service.Env["CDS_SERVICE_ARGS"]; ok {
		cmdArgs = hatchery.ParseArgs(sa)
	}
	if cmdArgs == nil {
		cmdArgs = []string{}
	}

	env := make([]string, 0, len(service.Env))
	for key, val := range service.Env {
		env = append(env, key+"="+val)
	}

	serviceName := sName + "-" + spawnArgs.WorkerName

	// labels are used to make container cleanup easier. We "link" the service to its worker this way.
	labels := map[string]string{
		LabelServiceName: serviceName,
		LabelHatchery:    h.Config.Name,
		LabelJobID:       spawnArgs.JobID,
	}

	if spawnArgs.JobID != "0" {
		labels[hatchery.LabelServiceProjectKey] = spawnArgs.ProjectKey
		labels[hatchery.LabelServiceWorkflowName] = spawnArgs.WorkflowName
		labels[hatchery.LabelServiceWorkflowID] = fmt.Sprintf("%d", spawnArgs.WorkflowID)
		labels[hatchery.LabelServiceRunID] = spawnArgs.RunID
		labels[hatchery.LabelServiceRunJobID] = spawnArgs.RunJobID
		labels[hatchery.LabelServiceJobName] = spawnArgs.JobName
		labels[hatchery.LabelServiceJobID] = spawnArgs.JobID
		labels[hatchery.LabelServiceReqName] = sName
		labels[hatchery.LabelServiceVersion] = hatchery.ValueLabelServiceVersion2
		labels[hatchery.LabelServiceWorker] = spawnArgs.WorkerName

		labels[hatchery.LabelServiceRunNumber] = strconv.FormatInt(spawnArgs.RunNumber, 10)
		labels[hatchery.LabelServiceRunAttempt] = strconv.FormatInt(spawnArgs.RunAttempt, 10)
		labels[hatchery.LabelServiceRegion] = spawnArgs.Region
	}

	args := containerArgs{
		name:         serviceName,
		image:        service.Image,
		network:      network,
		networkAlias: sName,
		cmd:          cmdArgs,
		env:          env,
		labels:       labels,
		memory:       serviceMemory,
		memorySwap:   serviceMemorySwap,
		entryPoint:   nil,
	}

	if err := h.createAndStartContainer(ctx, dockerClient, args, spawnArgs); err != nil {
		log.Warn(sdk.ContextWithStacktrace(ctx, err), "unable to start required container on %s: %s", dockerClient.name, err)
		return serviceName, err
	}

	return serviceName, nil
}

// ModelType returns type of hatchery
func (*HatcherySwarm) ModelType() string {
	return sdk.Docker
}

const (
	timeoutPullImage = 10 * time.Minute
)

// CanSpawn checks if the model can be spawned by this hatchery
// it checks on every docker engine is one of the docker has availability
func (h *HatcherySwarm) CanSpawn(ctx context.Context, model sdk.WorkerStarterWorkerModel, jobID string, requirements []sdk.Requirement) bool {
	ctx, end := telemetry.Span(ctx, "swarm.CanSpawn", telemetry.Tag(telemetry.TagWorker, model.GetName()))
	defer end()

	// For workflow v2, check os/arch of worker model
	if model.ModelV2 != nil {
		modelOSArch := model.ModelV2.OSArch
		if !slices.Contains(h.Config.OSArch, modelOSArch) {
			log.Debug(ctx, "CanSpawn> Job %s with worker model %s cannot be spawned. Got osarch %s and want %s", jobID, model.ModelV2.Name, modelOSArch, h.Config.OSArch)
			return false
		}
	}

	// Hostname requirement are not supported
	for _, r := range requirements {
		if r.Type == sdk.HostnameRequirement {
			log.Debug(ctx, "CanSpawn> Job %s has a hostname requirement. Swarm can't spawn a worker for this job", jobID)
			return false
		}
	}

	// Check excluded binaries according config if not model was set
	if len(h.Config.ExcludedBinariesRequirement) > 0 && model.ModelV1 == nil && model.ModelV2 == nil {
		var binaries []string
		for _, r := range requirements {
			if r.Type == sdk.BinaryRequirement {
				binaries = append(binaries, r.Value)
			}
		}
		for _, r := range h.Config.ExcludedBinariesRequirement {
			if slices.ContainsFunc(binaries, func(b string) bool { return r == b }) {
				log.Debug(ctx, "CanSpawn> Job %s can't spawn because no model is defined and has an excluded %q binary requirement: %v", jobID, r, binaries)
				return false
			}
		}
	}

	return true
}

func (h *HatcherySwarm) CanAllocateResources(ctx context.Context, model sdk.WorkerStarterWorkerModel, jobID string, requirements []sdk.Requirement) (bool, error) {
	needed := containersNeeded(requirements)
	if h.exceedsEveryEngine(needed) {
		// The job is taken for SpawnWorker to fail it with the reason, rather than left in the queue without one.
		return true, nil
	}
	var lastError error
	var full bool
	for dockerName, dockerClient := range h.dockerClients {
		if !dockerClient.available() {
			continue
		}
		// List all containers to check if we can spawn a new one
		cs, err := h.getContainers(ctx, dockerClient, container.ListOptions{All: true})
		if err != nil {
			log.Error(ctx, "hatchery> swarm> CanSpawn> Unable to list containers on %s: %s", dockerName, err)
			lastError = err
			continue
		}

		h.engineChoice.Lock()
		nbContainersFromHatchery := len(cs) + dockerClient.reserved
		h.engineChoice.Unlock()

		// Checking the number of container on each docker engine
		if nbContainersFromHatchery+needed > dockerClient.MaxContainers {
			log.Debug(ctx, "hatchery> swarm> CanSpawn> max containers reached on %s. current:%d needed:%d max:%d", dockerName, nbContainersFromHatchery, needed, dockerClient.MaxContainers)
			full = true
			continue
		}
		return true, nil
	}
	if full {
		hatchery.RecordLimitReached(h, sdk.HatcheryLimitContainers)
	}
	return false, lastError
}

// containersNeeded counts the worker and the services started next to it.
func containersNeeded(requirements []sdk.Requirement) int {
	needed := 1
	for _, r := range requirements {
		if r.Type == sdk.ServiceRequirement {
			needed++
		}
	}
	return needed
}

// exceedsEveryEngine tells if no engine could hold the containers, even empty: waiting would not help.
func (h *HatcherySwarm) exceedsEveryEngine(needed int) bool {
	for _, c := range h.dockerClients {
		if needed <= c.MaxContainers {
			return false
		}
	}
	return len(h.dockerClients) > 0
}

// WorkersStarted returns the number of instances started but
// not necessarily register on CDS yet
func (h *HatcherySwarm) WorkersStarted(ctx context.Context) ([]string, error) {
	ctx, end := telemetry.Span(ctx, "hatchery.WorkersStarted")
	defer end()
	res := make([]string, 0)
	var errs []error
	for _, dockerClient := range h.dockerClients {
		containers, err := h.getContainers(ctx, dockerClient, container.ListOptions{All: true})
		if err != nil {
			errs = append(errs, err)
			continue
		}
		workers := containers.FilterWorkers()
		for _, w := range workers {
			res = append(res, w.Labels[LabelWorkerName])
		}
	}
	if len(errs) == 0 {
		return res, nil
	}
	if len(errs) == len(h.dockerClients) {
		return nil, sdk.WrapError(errors.Join(errs...), "unable to list containers")
	}
	return res, fmt.Errorf("%w: %v", hatchery.ErrIncompleteWorkersStarted, errors.Join(errs...))
}

// Start inits client and routines for hatchery
func (h *HatcherySwarm) Start(ctx context.Context) error {
	return hatchery.Create(ctx, h)
}

// Serve start the hatchery server
func (h *HatcherySwarm) Serve(ctx context.Context) error {
	return h.CommonServe(ctx, h)
}

// Configuration returns Hatchery CommonConfiguration
func (h *HatcherySwarm) Configuration() service.HatcheryCommonConfiguration {
	return h.Config.HatcheryCommonConfiguration
}

// WorkerModelsEnabled returns Worker model enabled
func (h *HatcherySwarm) WorkerModelsEnabled() ([]sdk.Model, error) {
	return h.CDSClient().WorkerModelEnabledList()
}

// WorkerModelSecretList returns secret for given model.
func (h *HatcherySwarm) WorkerModelSecretList(m sdk.Model) (sdk.WorkerModelSecrets, error) {
	return h.CDSClient().WorkerModelSecretList(m.Group.Name, m.Name)
}

func (h *HatcherySwarm) routines(ctx context.Context) {
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			h.GoRoutines.Exec(ctx, "getServicesLogs", func(ctx context.Context) {
				if err := h.getServicesLogs(); err != nil {
					log.Error(ctx, "Hatchery> swarm> Cannot get service logs : %v", err)
				}
			})

			h.GoRoutines.Exec(ctx, "killAwolWorker", func(ctx context.Context) {
				_ = h.killAwolWorker(ctx)
			})

			h.GoRoutines.Exec(ctx, "refreshDrainedEngines", func(ctx context.Context) {
				h.refreshDrainedEngines(ctx)
			})
		case <-ctx.Done():
			if ctx.Err() != nil {
				log.Error(ctx, "Hatchery> Swarm> Exiting routines")
			}
			return
		}
	}
}

// refreshDrainedEngines reads the drain label of each docker engine; an engine that does not answer keeps its previous state.
func (h *HatcherySwarm) refreshDrainedEngines(ctx context.Context) {
	for dockerName, dockerClient := range h.dockerClients {
		ctxInfo, cancel := context.WithTimeout(ctx, 5*time.Second)
		info, err := dockerClient.Info(ctxInfo)
		cancel()
		if err != nil {
			log.Debug(ctx, "hatchery> swarm> refreshDrainedEngines> unable to get info from %s: %v", dockerName, err)
			continue
		}
		drained := slices.Contains(info.Labels, EngineLabelDrain)
		if dockerClient.drained.Swap(drained) != drained {
			log.Info(ctx, "hatchery> swarm> docker engine %s drained: %t", dockerName, drained)
		}
	}
}

func (h *HatcherySwarm) listAwolWorkers(dockerClientName string, containers Containers) (Containers, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	apiworkers, err := h.WorkerList(ctx)
	if err != nil {
		return nil, sdk.WrapError(err, "Cannot get workers on %s", dockerClientName)
	}

	workers := containers.FilterWorkers()

	//Checking workers
	oldContainers := make(Containers, 0, len(workers))
	for _, c := range workers {
		if !strings.Contains(c.Status, "Exited") && time.Now().Add(-3*time.Minute).Unix() < c.Created {
			log.Debug(ctx, "hatchery> swarm> listAwolWorkers> container %s(status=%s) is too young", c.Names[0], c.Status)
			continue
		}

		//If there isn't any worker registered on the API. Kill the container
		if len(apiworkers) == 0 {
			log.Debug(ctx, "hatchery> swarm> listAwolWorkers> no apiworkers returned by api container %s will be deleted", c.Names[0])
			oldContainers = append(oldContainers, c)
			continue
		}
		//Loop on all worker registered on the API
		//Try to find the worker matching this container
		var found = false
		for _, n := range apiworkers {
			if n.GetName() == c.Names[0] || n.GetName() == strings.Replace(c.Names[0], "/", "", 1) {
				found = true
				// If worker is disabled, kill it
				if n.GetStatus() == sdk.StatusDisabled {
					log.Debug(ctx, "hatchery> swarm> listAwolWorkers> Worker %s is disabled. Kill it with fire!", c.Names[0])
					oldContainers = append(oldContainers, c)
					break
				}
			}
		}
		//If the container doesn't match any worker : Kill it.
		if !found {
			log.Debug(ctx, "hatchery> swarm> listAwolWorkers> container %s not found on apiworkers", c.Names[0])
			oldContainers = append(oldContainers, c)
		}
	}

	return oldContainers, nil
}

func (h *HatcherySwarm) killAwolWorker(ctx context.Context) error {
	for _, dockerClient := range h.dockerClients {
		containers, err := h.getContainers(ctx, dockerClient, container.ListOptions{All: true})
		if err != nil {
			log.Warn(ctx, "hatchery> swarm> killAwolWorker> Cannot list containers: %s on %s", err, dockerClient.name)
			continue
		}

		oldContainers, err := h.listAwolWorkers(dockerClient.name, containers)
		if err != nil {
			log.Warn(ctx, "hatchery> swarm> killAwolWorker> Cannot list workers %s on %s", err, dockerClient.name)
			return err
		}

		// Delete the workers
		for _, c := range oldContainers {
			log.Debug(ctx, "hatchery> swarm> killAwolWorker> Delete worker %s on %s", c.Names[0], dockerClient.name)
			if err := h.killAndRemove(ctx, dockerClient, c.ID, containers); err != nil {
				log.Debug(ctx, "hatchery> swarm> killAwolWorker> %v", err)
			}
		}

		// creating a map of containers names
		mContainers := map[string]struct{}{}
		for i := range containers {
			name := strings.TrimPrefix(containers[i].Names[0], "/") // docker returns name prefixed by a /
			mContainers[name] = struct{}{}
		}

		// Checking services
		for _, c := range containers {
			// checks if the container is a service based on its labels
			if c.Labels[hatchery.LabelServiceWorker] == "" {
				continue
			}
			// if the worker associated to this service is still alive do not kill the service
			if _, workerStillAlive := mContainers[c.Labels[hatchery.LabelServiceWorker]]; workerStillAlive {
				continue
			}

			if !strings.Contains(c.Status, "Exited") && time.Now().Add(-3*time.Minute).Unix() < c.Created {
				log.Debug(ctx, "hatchery> swarm> killAwolWorker> container %s(status=%s) is too young - service associated to worker %s", c.Names[0], c.Status, c.Labels[hatchery.LabelServiceWorker])
				continue
			}

			// Send final logs before deleting service container
			jobIdentifiers := hatchery.GetServiceIdentifiersFromLabels(c.Labels)
			if jobIdentifiers == nil {
				continue
			}

			hatcheryData := hatchery.HatcheryDataServiceLog{
				Name:         h.Name(),
				HatcheryV2ID: h.V2HatcheryID,
			}
			if h.Service() != nil {
				hatcheryData.ServiceID = h.Service().ID
			}
			endLog := hatchery.PrepareCommonLogMessage(hatcheryData, *jobIdentifiers, c.Labels)
			endLog.Value = string("End of Job")
			endLog.Signature.Timestamp = time.Now().UnixNano()

			h.Common.SendServiceLog(ctx, []cdslog.Message{endLog}, sdk.StatusTerminated)

			log.Debug(ctx, "hatchery> swarm> killAwolWorker> Delete worker (service) %s on %s", c.Names[0], dockerClient.name)
			if err := h.killAndRemove(ctx, dockerClient, c.ID, containers); err != nil {
				log.Error(ctx, "hatchery> swarm> killAwolWorker> service %v on %s", err, dockerClient.name)
			}
			continue
		}
	}
	return h.killAwolNetworks(ctx)
}

// NeedRegistration return true if worker model need regsitration
func (h *HatcherySwarm) NeedRegistration(ctx context.Context, m *sdk.Model) bool {
	if m.NeedRegistration || m.LastRegistration.Unix() < m.UserLastModified.Unix() {
		return true
	}
	return false
}
