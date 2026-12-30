package kubernetes

import (
	"bytes"
	"context"
	"fmt"
	"html/template"
	"slices"
	"strconv"
	"strings"
	"time"

	jwt "github.com/golang-jwt/jwt/v4"
	"github.com/gorilla/mux"
	"github.com/rockbears/log"

	apiv1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	_ "k8s.io/client-go/plugin/pkg/client/auth"

	"github.com/ovh/cds/engine/api"
	"github.com/ovh/cds/engine/service"
	"github.com/ovh/cds/sdk"
	"github.com/ovh/cds/sdk/cdsclient"
	"github.com/ovh/cds/sdk/hatchery"
	"github.com/ovh/cds/sdk/telemetry"
)

// New instanciates a new hatchery local
func New() *HatcheryKubernetes {
	s := new(HatcheryKubernetes)
	s.GoRoutines = sdk.NewGoRoutines(context.Background())
	return s
}

var _ hatchery.InterfaceWithModels = new(HatcheryKubernetes)
var _ hatchery.InterfaceWithCapacity = new(HatcheryKubernetes)
var _ hatchery.InterfaceWithLimitsReached = new(HatcheryKubernetes)

// InitHatchery register local hatchery with its worker model
func (h *HatcheryKubernetes) InitHatchery(ctx context.Context) error {
	if err := h.Common.Init(ctx, h); err != nil {
		return err
	}
	h.GoRoutines.Run(ctx, "hatchery kubernetes routines", func(ctx context.Context) {
		h.routines(ctx)
	})

	h.GoRoutines.RunWithRestart(ctx, "hatchery kubernetes watcher", func(ctx context.Context) {
		if err := h.WatchPodEvents(ctx); err != nil {
			log.ErrorWithStackTrace(ctx, err)
		}
	})

	return nil
}

func (h *HatcheryKubernetes) WatchPodEvents(ctx context.Context) error {
	opts := metav1.ListOptions{
		FieldSelector: "involvedObject.kind=Pod",
		Watch:         true,
	}
	// requires "watch" permission on events in clusterrole
	watcher, err := h.kubeClient.Events(ctx, h.Config.Namespace, opts)
	if err != nil {
		return err
	}
	watchCh := watcher.ResultChan()
	defer watcher.Stop()
	for event := range watchCh {
		switch x := event.Object.(type) {
		case *apiv1.Event:
			log.Info(ctx, "kubernetes event - time: %v, object: %s, reason: %s, message: %s, component: %s, host: %s", x.ObjectMeta.CreationTimestamp, x.ObjectMeta.Name, x.Reason, x.Message, x.Source.Component, x.Source.Host)
		}
	}
	return nil
}

// Init cdsclient config.
func (h *HatcheryKubernetes) Init(config interface{}) (cdsclient.ServiceConfig, error) {
	var cfg cdsclient.ServiceConfig
	sConfig, ok := config.(HatcheryConfiguration)
	if !ok {
		return cfg, sdk.WithStack(fmt.Errorf("invalid kubernetes hatchery configuration"))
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
func (h *HatcheryKubernetes) ApplyConfiguration(cfg interface{}) error {
	if err := h.CheckConfiguration(cfg); err != nil {
		return err
	}

	var ok bool
	h.Config, ok = cfg.(HatcheryConfiguration)
	if !ok {
		return sdk.WithStack(fmt.Errorf("invalid configuration"))
	}

	if len(h.Config.OSArch) == 0 {
		h.Config.OSArch = []string{"linux/amd64"}
	}

	var err error
	h.kubeClient, err = initKubeClient(h.Config)
	if err != nil {
		return err
	}

	h.Common.Common.ServiceName = h.Config.Name
	h.Common.Common.ServiceType = sdk.TypeHatchery
	h.HTTPURL = h.Config.URL
	h.MaxHeartbeatFailures = h.Config.API.MaxHeartbeatFailures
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
func (h *HatcheryKubernetes) Status(ctx context.Context) *sdk.MonitoringStatus {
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
func (h *HatcheryKubernetes) CheckConfiguration(cfg interface{}) error {
	hconfig, ok := cfg.(HatcheryConfiguration)
	if !ok {
		return sdk.WithStack(fmt.Errorf("invalid hatchery kubernetes configuration"))
	}

	if err := hconfig.Check(); err != nil {
		return sdk.WithStack(fmt.Errorf("invalid hatchery kubernetes configuration: %v", err))
	}

	if hconfig.Namespace == "" {
		return sdk.WithStack(fmt.Errorf("missing valid kubernetes namespace"))
	}

	return nil
}

func (h *HatcheryKubernetes) Signin(ctx context.Context, clientConfig cdsclient.ServiceConfig, srvConfig interface{}) error {
	if err := h.Common.Signin(ctx, clientConfig, srvConfig); err != nil {
		return err
	}
	if err := h.Common.SigninV2(ctx, clientConfig, srvConfig); err != nil {
		return err
	}
	return nil
}

// Start inits client and routines for hatchery
func (h *HatcheryKubernetes) Start(ctx context.Context) error {
	return hatchery.Create(ctx, h)
}

// Serve start the hatchery server
func (h *HatcheryKubernetes) Serve(ctx context.Context) error {
	return h.CommonServe(ctx, h)
}

// Configuration returns Hatchery CommonConfiguration
func (h *HatcheryKubernetes) Configuration() service.HatcheryCommonConfiguration {
	return h.Config.HatcheryCommonConfiguration
}

// ModelType returns type of hatchery
func (*HatcheryKubernetes) ModelType() string {
	return sdk.Docker
}

// WorkerModelsEnabled returns Worker model enabled.
func (h *HatcheryKubernetes) WorkerModelsEnabled() ([]sdk.Model, error) {
	return h.CDSClient().WorkerModelEnabledList()
}

// WorkerModelSecretList returns secret for given model.
func (h *HatcheryKubernetes) WorkerModelSecretList(m sdk.Model) (sdk.WorkerModelSecrets, error) {
	return h.CDSClient().WorkerModelSecretList(m.Group.Name, m.Name)
}

// CanSpawn return wether or not hatchery can spawn model.
// requirements are not supported
func (h *HatcheryKubernetes) CanSpawn(ctx context.Context, model sdk.WorkerStarterWorkerModel, jobID string, requirements []sdk.Requirement) bool {
	ctx, end := telemetry.Span(ctx, "kubernetes.CanSpawn")
	defer end()

	// For workflow v2, check os/arch of worker model
	if model.ModelV2 != nil {
		modelOSArch := model.ModelV2.OSArch
		if !slices.Contains(h.Config.OSArch, modelOSArch) {
			log.Debug(ctx, "CanSpawn> Job %s with worker model %s cannot be spawned. Got osarch %s and want %s", jobID, model.ModelV2.Name, modelOSArch, h.Config.OSArch)
			return false
		}
	}

	// Service and Hostname requirement are not supported
	for _, r := range requirements {
		if r.Type == sdk.HostnameRequirement {
			log.Debug(ctx, "CanSpawn> Job %s has a hostname requirement. Kubernetes can't spawn a worker for this job", jobID)
			return false
		}
	}
	return true
}

func (h *HatcheryKubernetes) CanAllocateResources(ctx context.Context, model sdk.WorkerStarterWorkerModel, jobID string, requirements []sdk.Requirement) (bool, error) {
	return true, nil
}

// SpawnWorker starts a new worker process
func (h *HatcheryKubernetes) SpawnWorker(ctx context.Context, spawnArgs hatchery.SpawnArguments) error {
	ctx, end := telemetry.Span(ctx, "HatcheryKubernetes.SpawnWorker",
		telemetry.Tag(telemetry.TagWorkflowNodeJobRun, spawnArgs.JobID),
		telemetry.Tag(telemetry.TagWorker, spawnArgs.WorkerName))
	defer end()

	if sdk.IsJobIDForRegister(spawnArgs.JobID) && !spawnArgs.RegisterOnly {
		return sdk.WithStack(fmt.Errorf("no job ID and no register"))
	}

	var logJob string
	if !sdk.IsJobIDForRegister(spawnArgs.JobID) {
		logJob = fmt.Sprintf("for workflow job %s,", spawnArgs.JobID)
	}

	cpu := h.Config.DefaultCPU
	if cpu == "" {
		cpu = "500m"
	}

	memory := int64(h.Config.DefaultMemory)
	if memory == 0 {
		memory = 1024
	}
	if spawnArgs.Model.Memory != 0 {
		memory = spawnArgs.Model.Memory
	}

	for _, r := range spawnArgs.Requirements {
		if r.Type == sdk.MemoryRequirement {
			var err error
			memory, err = strconv.ParseInt(r.Value, 10, 64)
			if err != nil {
				log.Warn(ctx, "spawnKubernetesDockerWorker> %s unable to parse memory requirement %d: %v", logJob, memory, err)
				return err
			}
			break
		}
	}

	ephemeralStorage := h.Config.DefaultEphemeralStorage
	if ephemeralStorage == "" {
		ephemeralStorage = "1Gi"
	}

	workerConfig := h.GenerateWorkerConfig(ctx, h, spawnArgs)
	udataParam := struct {
		API string
	}{
		API: workerConfig.APIEndpoint,
	}

	tmpl, errt := template.New("cmd").Parse(spawnArgs.Model.GetCmd())
	if errt != nil {
		return errt
	}
	var buffer bytes.Buffer
	if errTmpl := tmpl.Execute(&buffer, udataParam); errTmpl != nil {
		return errTmpl
	}

	cmd := buffer.String()
	if spawnArgs.RegisterOnly {
		cmd += " register"
		memory = hatchery.MemoryRegisterContainer
		if h.Config.RegisterMemory > 0 {
			memory = int64(h.Config.RegisterMemory)
		}
	}

	envsWm := workerConfig.InjectEnvVars
	envsWm["CDS_MODEL_MEMORY"] = fmt.Sprintf("%d", memory)
	envsWm["CDS_FROM_WORKER_IMAGE"] = "true"

	for envName, envValue := range spawnArgs.Model.GetDockerEnvs() {
		envsWm[envName] = envValue
	}

	envs := make([]apiv1.EnvVar, len(envsWm))
	nEnv := 0
	for envName, envValue := range envsWm {
		envs[nEnv] = apiv1.EnvVar{Name: envName, Value: envValue}
		nEnv++
	}

	// Create secret for worker config
	configSecretName, err := h.createConfigSecret(ctx, workerConfig)
	if err != nil {
		return sdk.WrapError(err, "cannot create secret for config %s", workerConfig.Name)
	}
	envs = append(envs, apiv1.EnvVar{
		Name: "CDS_CONFIG",
		ValueFrom: &apiv1.EnvVarSource{
			SecretKeyRef: &apiv1.SecretKeySelector{
				LocalObjectReference: apiv1.LocalObjectReference{
					Name: configSecretName,
				},
				Key: "CDS_CONFIG",
			},
		},
	})

	var limits apiv1.ResourceList
	if h.Config.DisableCPULimit {
		limits = apiv1.ResourceList{
			apiv1.ResourceMemory:           *resource.NewScaledQuantity(memory, resource.Mega),
			apiv1.ResourceEphemeralStorage: resource.MustParse(ephemeralStorage),
		}
	} else {
		limits = apiv1.ResourceList{
			apiv1.ResourceCPU:              resource.MustParse(cpu),
			apiv1.ResourceMemory:           *resource.NewScaledQuantity(memory, resource.Mega),
			apiv1.ResourceEphemeralStorage: resource.MustParse(ephemeralStorage),
		}
	}

	var gracePeriodSecs int64
	podSchema := apiv1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name:                       spawnArgs.WorkerName,
			Namespace:                  h.Config.Namespace,
			DeletionGracePeriodSeconds: &gracePeriodSecs,
			Labels: map[string]string{
				LABEL_HATCHERY_NAME: h.Configuration().Name,
				LABEL_WORKER_NAME:   workerConfig.Name,
			},
			Annotations: map[string]string{},
		},
		Spec: apiv1.PodSpec{
			SecurityContext:               h.Config.WorkerPodSecurityContext.DeepCopy(),
			RestartPolicy:                 apiv1.RestartPolicyNever,
			TerminationGracePeriodSeconds: &gracePeriodSecs,
			Containers: []apiv1.Container{
				{
					Name:            spawnArgs.WorkerName,
					Image:           spawnArgs.Model.GetDockerImage(),
					ImagePullPolicy: apiv1.PullAlways,
					Env:             envs,
					Command:         strings.Fields(spawnArgs.Model.GetShell()),
					Args:            []string{cmd},
					Resources: apiv1.ResourceRequirements{
						Requests: apiv1.ResourceList{
							apiv1.ResourceCPU:              resource.MustParse(cpu),
							apiv1.ResourceMemory:           *resource.NewScaledQuantity(memory, resource.Mega),
							apiv1.ResourceEphemeralStorage: resource.MustParse(ephemeralStorage),
						},
						Limits: limits,
					},
				},
			},
		},
	}

	if hatchery.IsJobV2Spawn(spawnArgs) {
		podSchema.ObjectMeta.Labels[hatchery.LabelServiceRunJobID] = spawnArgs.JobID
	}

	// Set custom annotation on pod if needed
	for _, a := range h.Config.CustomAnnotations {
		if a.Key != "" && a.Value != "" {
			podSchema.Annotations[a.Key] = a.Value
		}
	}

	// Check here to add secret if needed
	if spawnArgs.Model.IsPrivate() || (spawnArgs.Model.GetDockerUsername() != "" && spawnArgs.Model.GetDockerPassword() != "") {
		secretRegistryName, err := h.createRegistrySecret(ctx, spawnArgs.Model, workerConfig.Name)
		if err != nil {
			return sdk.WrapError(err, "cannot create registry secret for worker %s", workerConfig.Name)
		}
		podSchema.Spec.ImagePullSecrets = []apiv1.LocalObjectReference{{Name: secretRegistryName}}
	}

	var services []sdk.Requirement
	for _, req := range spawnArgs.Requirements {
		if req.Type == sdk.ServiceRequirement {
			services = append(services, req)
		}
	}

	if len(services) > 0 {
		podSchema.Spec.HostAliases = make([]apiv1.HostAlias, 1)
		podSchema.Spec.HostAliases[0] = apiv1.HostAlias{IP: "127.0.0.1", Hostnames: make([]string, len(services)+1)}
		podSchema.Spec.HostAliases[0].Hostnames[0] = "worker"
	}

	serviceCPU := h.Config.DefaultServiceCPU
	if serviceCPU == "" {
		serviceCPU = "256m"
	}

	serviceMemory := int64(h.Config.DefaultServiceMemory)
	if serviceMemory == 0 {
		serviceMemory = 512
	}

	serviceEphemeralStorage := h.Config.DefaultServiceEphemeralStorage
	if serviceEphemeralStorage == "" {
		serviceEphemeralStorage = "512Mi"
	}

	// services job v1
	for nService, serv := range services {
		//name= <alias> => the name of the host put in /etc/hosts of the worker
		//value= "postgres:latest env_1=blabla env_2=blabla"" => we can add env variables in requirement name
		img, envm := hatchery.ParseRequirementModel(serv.Value)

		if sm, ok := envm["CDS_SERVICE_MEMORY"]; ok {
			var err error
			serviceMemory, err = strconv.ParseInt(sm, 10, 64)
			if err != nil {
				log.Warn(ctx, "hatchery> kubernetes> SpawnWorker> Unable to parse CDS_SERVICE_MEMORY value '%s': %s", sm, err)
				continue
			}
			delete(envm, "CDS_SERVICE_MEMORY")
		}

		servContainer := apiv1.Container{
			Name:  fmt.Sprintf("service-%d-%s", serv.ID, strings.ToLower(serv.Name)),
			Image: img,
			Resources: apiv1.ResourceRequirements{
				Requests: apiv1.ResourceList{
					apiv1.ResourceCPU:              resource.MustParse(serviceCPU),
					apiv1.ResourceMemory:           *resource.NewScaledQuantity(serviceMemory, resource.Mega),
					apiv1.ResourceEphemeralStorage: resource.MustParse(serviceEphemeralStorage),
				},
				Limits: apiv1.ResourceList{
					apiv1.ResourceCPU:              resource.MustParse(serviceCPU),
					apiv1.ResourceMemory:           *resource.NewScaledQuantity(serviceMemory, resource.Mega),
					apiv1.ResourceEphemeralStorage: resource.MustParse(serviceEphemeralStorage),
				},
			},
		}

		if sa, ok := envm["CDS_SERVICE_ARGS"]; ok {
			servContainer.Args = hatchery.ParseArgs(sa)
			delete(envm, "CDS_SERVICE_ARGS")
		}

		if len(envm) > 0 {
			servContainer.Env = make([]apiv1.EnvVar, 0, len(envm))
			for key, val := range envm {
				servContainer.Env = append(servContainer.Env, apiv1.EnvVar{Name: key, Value: val})
			}
		}

		podSchema.ObjectMeta.Labels[hatchery.LabelServiceJobID] = spawnArgs.JobID
		podSchema.ObjectMeta.Labels[hatchery.LabelServiceNodeRunID] = fmt.Sprintf("%d", spawnArgs.NodeRunID)
		podSchema.ObjectMeta.Labels[hatchery.LabelServiceProjectKey] = spawnArgs.ProjectKey
		podSchema.ObjectMeta.Labels[hatchery.LabelServiceWorkflowName] = spawnArgs.WorkflowName
		podSchema.ObjectMeta.Labels[hatchery.LabelServiceWorkflowID] = fmt.Sprintf("%d", spawnArgs.WorkflowID)
		podSchema.ObjectMeta.Labels[hatchery.LabelServiceRunID] = spawnArgs.RunID
		podSchema.ObjectMeta.Labels[hatchery.LabelServiceNodeRunName] = spawnArgs.NodeRunName
		podSchema.ObjectMeta.Annotations[hatchery.LabelServiceJobName] = spawnArgs.JobName

		podSchema.Spec.Containers = append(podSchema.Spec.Containers, servContainer)
		podSchema.Spec.HostAliases[0].Hostnames[nService+1] = strings.ToLower(serv.Name)
	}

	// Create services V2
	var nService int
	if len(spawnArgs.Services) > 0 {
		podSchema.Spec.HostAliases = make([]apiv1.HostAlias, 1)
		podSchema.Spec.HostAliases[0] = apiv1.HostAlias{IP: "127.0.0.1", Hostnames: make([]string, len(spawnArgs.Services)+1)}
		podSchema.Spec.HostAliases[0].Hostnames[0] = "worker"
	}

	for sName, service := range spawnArgs.Services {
		serviceContainer, err := h.SpawnWorkerService(ctx, spawnArgs, &podSchema, nService, sName, service)
		if err != nil {
			return err
		}
		podSchema.Spec.Containers = append(podSchema.Spec.Containers, serviceContainer)
		podSchema.Spec.HostAliases[0].Hostnames[nService+1] = strings.ToLower(sName)
		nService++
	}

	for i := range podSchema.Spec.Containers {
		podSchema.Spec.Containers[i].SecurityContext = h.Config.WorkerContainerSecurityContext.DeepCopy()
	}

	_, err = h.kubeClient.PodCreate(ctx, h.Config.Namespace, &podSchema, metav1.CreateOptions{})
	if err != nil {
		if strings.Contains(err.Error(), "exceeded quota") {
			hatchery.RecordLimitReached(h, sdk.HatcheryLimitProvider)
		}
		return sdk.WithStack(err)
	}
	log.Debug(ctx, "hatchery> kubernetes> SpawnWorker> %s > Pod created", spawnArgs.WorkerName)

	hatchery.SendJobAllocation(ctx, h, spawnArgs, containerAllocation(podSchema.Spec.Containers[0]))
	return nil
}

func (h *HatcheryKubernetes) SpawnWorkerService(ctx context.Context, spawnArgs hatchery.SpawnArguments, podSchema *apiv1.Pod, nService int, sName string, service sdk.V2JobService) (apiv1.Container, error) {
	serviceMemory := int64(1024)
	if sm, ok := service.Env["CDS_SERVICE_MEMORY"]; ok {
		i, err := strconv.ParseUint(sm, 10, 32)
		if err != nil {
			log.Warn(ctx, "SpawnWorker> Unable to parse service option CDS_SERVICE_MEMORY=%s : %s", sm, err)
		} else {
			serviceMemory = int64(i)
		}
	}

	serviceCPU := h.Config.DefaultServiceCPU
	if serviceCPU == "" {
		serviceCPU = "256m"
	}

	serviceEphemeralStorage := h.Config.DefaultServiceEphemeralStorage
	if serviceEphemeralStorage == "" {
		serviceEphemeralStorage = "512Mi"
	}

	serviceContainer := apiv1.Container{
		// this name is used into service logs get, see containerServiceNameRegexp
		Name:  fmt.Sprintf("service-%d-%s", nService, strings.ToLower(sName)),
		Image: service.Image,
		Resources: apiv1.ResourceRequirements{
			Requests: apiv1.ResourceList{
				apiv1.ResourceCPU:              resource.MustParse(serviceCPU),
				apiv1.ResourceMemory:           *resource.NewScaledQuantity(serviceMemory, resource.Mega),
				apiv1.ResourceEphemeralStorage: resource.MustParse(serviceEphemeralStorage),
			},
			Limits: apiv1.ResourceList{
				apiv1.ResourceCPU:              resource.MustParse(serviceCPU),
				apiv1.ResourceMemory:           *resource.NewScaledQuantity(serviceMemory, resource.Mega),
				apiv1.ResourceEphemeralStorage: resource.MustParse(serviceEphemeralStorage),
			},
		},
	}

	if len(service.Env) > 0 {
		serviceContainer.Env = make([]apiv1.EnvVar, 0, len(service.Env))
		for key, val := range service.Env {
			serviceContainer.Env = append(serviceContainer.Env, apiv1.EnvVar{Name: key, Value: val})
		}
	}

	podSchema.ObjectMeta.Labels[hatchery.LabelServiceProjectKey] = spawnArgs.ProjectKey
	podSchema.ObjectMeta.Labels[hatchery.LabelServiceWorkflowName] = spawnArgs.WorkflowName
	podSchema.ObjectMeta.Labels[hatchery.LabelServiceWorkflowID] = fmt.Sprintf("%d", spawnArgs.WorkflowID)
	podSchema.ObjectMeta.Labels[hatchery.LabelServiceRunID] = spawnArgs.RunID
	podSchema.ObjectMeta.Labels[hatchery.LabelServiceRunJobID] = spawnArgs.RunJobID
	podSchema.ObjectMeta.Labels[hatchery.LabelServiceJobName] = spawnArgs.JobName
	podSchema.ObjectMeta.Labels[hatchery.LabelServiceJobID] = spawnArgs.JobID
	podSchema.ObjectMeta.Labels[hatchery.LabelServiceReqName] = sName
	podSchema.ObjectMeta.Labels[hatchery.LabelServiceVersion] = hatchery.ValueLabelServiceVersion2
	podSchema.ObjectMeta.Labels[hatchery.LabelServiceWorker] = spawnArgs.WorkerName
	podSchema.ObjectMeta.Annotations[hatchery.LabelServiceJobName] = spawnArgs.JobName

	podSchema.ObjectMeta.Labels[hatchery.LabelServiceRunNumber] = strconv.FormatInt(spawnArgs.RunNumber, 10)
	podSchema.ObjectMeta.Labels[hatchery.LabelServiceRunAttempt] = strconv.FormatInt(spawnArgs.RunAttempt, 10)
	podSchema.ObjectMeta.Labels[hatchery.LabelServiceRegion] = spawnArgs.Region

	return serviceContainer, nil
}

// WorkersStarted returns the number of instances started but
// not necessarily register on CDS yet
func (h *HatcheryKubernetes) WorkersStarted(ctx context.Context) ([]string, error) {
	list, err := h.kubeClient.PodList(ctx, h.Config.Namespace, metav1.ListOptions{
		LabelSelector: fmt.Sprintf("%s=%s,%s", LABEL_HATCHERY_NAME, h.Config.Name, LABEL_WORKER_NAME),
	})
	if err != nil {
		return nil, sdk.WrapError(err, "unable to list pods on namespace %s", h.Config.Namespace)
	}
	workerNames := make([]string, 0, list.Size())
	for _, pod := range list.Items {
		workerNames = append(workerNames, pod.GetName())
	}
	return workerNames, nil
}

// NeedRegistration return true if worker model need regsitration
func (h *HatcheryKubernetes) NeedRegistration(_ context.Context, m *sdk.Model) bool {
	if m.NeedRegistration || m.LastRegistration.Unix() < m.UserLastModified.Unix() {
		return true
	}
	return false
}

func (h *HatcheryKubernetes) routines(ctx context.Context) {
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()

	deleteSecretsInterval := 10 * time.Minute
	if h.Config.DeleteSecretsInterval > 0 {
		deleteSecretsInterval = time.Duration(h.Config.DeleteSecretsInterval) * time.Second
	}

	tickerSecrets := time.NewTicker(deleteSecretsInterval)
	defer tickerSecrets.Stop()

	killAwolWorkersInterval := 10 * time.Second
	if h.Config.KillAwolWorkersInterval > 0 {
		killAwolWorkersInterval = time.Duration(h.Config.KillAwolWorkersInterval) * time.Second
	}

	tickerKillAwolWorkers := time.NewTicker(killAwolWorkersInterval)
	defer tickerKillAwolWorkers.Stop()

	for {
		select {
		case <-ticker.C:
			h.GoRoutines.Exec(ctx, "getServicesLogs", func(ctx context.Context) {
				if err := h.getServicesLogs(ctx); err != nil {
					log.ErrorWithStackTrace(ctx, sdk.WrapError(err, "cannot get service logs"))
				}
			})

		case <-tickerKillAwolWorkers.C:
			h.GoRoutines.Exec(ctx, "killAwolWorker", func(ctx context.Context) {
				if err := h.killAwolWorkers(ctx); err != nil {
					log.ErrorWithStackTrace(ctx, sdk.WrapError(err, "cannot delete awol worker"))
				}
			})

		case <-tickerSecrets.C:
			h.GoRoutines.Exec(ctx, "deleteSecrets", func(ctx context.Context) {
				if err := h.deleteSecrets(ctx); err != nil {
					log.ErrorWithStackTrace(ctx, sdk.WrapError(err, "cannot delete secrets"))
				}
			})
		case <-ctx.Done():
			if ctx.Err() != nil {
				log.Error(ctx, "Hatchery> Kubernetes> Exiting routines")
			}
			return
		}
	}
}
