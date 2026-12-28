package tart

import (
	"context"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gopkg.in/square/go-jose.v2"

	"github.com/ovh/cds/engine/worker/pkg/workerruntime"
	"github.com/ovh/cds/sdk"
	"github.com/ovh/cds/sdk/hatchery"
	"github.com/ovh/cds/sdk/jws"
	"github.com/ovh/cds/sdk/namesgenerator"
)

const testHatcheryName = "mac-hatchery"

// fakeTartAPI is a tart-api server: it checks the token as tart-api does
// (signature with the hatchery public key, audience) and records the calls
type fakeTartAPI struct {
	srv      *httptest.Server
	pub      *rsa.PublicKey
	audience string

	mu         sync.Mutex
	maxVMs     int
	runningVMs int
	postStatus int
	vms        []tartVM
	created    []createVMRequest
	deleted    []string
	tokens     []string
}

func newFakeTartAPI(t *testing.T, key *rsa.PrivateKey, audience string) *fakeTartAPI {
	f := &fakeTartAPI{pub: &key.PublicKey, audience: audience, maxVMs: 2}
	f.srv = httptest.NewTLSServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)
	return f
}

func writeAPIError(w http.ResponseWriter, status int, code string) {
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": code, "message": code})
}

func (f *fakeTartAPI) serve(w http.ResponseWriter, r *http.Request) {
	token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	var claims map[string]interface{}
	if err := jws.Verify(f.pub, token, &claims); err != nil || claims["aud"] != f.audience {
		writeAPIError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	f.tokens = append(f.tokens, token)
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/v1/status":
		_ = json.NewEncoder(w).Encode(tartStatus{MaxVMs: f.maxVMs, RunningVMs: f.runningVMs})
	case r.Method == http.MethodGet && r.URL.Path == "/v1/vms":
		vms := append([]tartVM{}, f.vms...)
		_ = json.NewEncoder(w).Encode(vms)
	case r.Method == http.MethodPost && r.URL.Path == "/v1/vms":
		switch f.postStatus {
		case http.StatusServiceUnavailable:
			writeAPIError(w, f.postStatus, "capacity_reached")
			return
		case http.StatusUnprocessableEntity:
			writeAPIError(w, f.postStatus, "unknown_image")
			return
		}
		var req createVMRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeAPIError(w, http.StatusBadRequest, "invalid_request")
			return
		}
		f.created = append(f.created, req)
		f.runningVMs++
		w.WriteHeader(http.StatusAccepted)
		_ = json.NewEncoder(w).Encode(tartVM{Name: req.Name, Image: req.Image, State: vmStateCreating, CreatedAt: time.Now()})
	case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/v1/vms/"):
		f.deleted = append(f.deleted, strings.TrimPrefix(r.URL.Path, "/v1/vms/"))
		w.WriteHeader(http.StatusAccepted)
	default:
		writeAPIError(w, http.StatusNotFound, "not_found")
	}
}

func certFingerprint(cert *x509.Certificate) string {
	sum := sha256.Sum256(cert.Raw)
	return hex.EncodeToString(sum[:])
}

func newTestKey(t *testing.T) *rsa.PrivateKey {
	key, err := jws.NewRandomRSAKey()
	require.NoError(t, err)
	return key
}

func newTestHatchery(t *testing.T, key *rsa.PrivateKey, fakes ...*fakeTartAPI) *HatcheryTart {
	h := New()
	h.Config.Name = testHatcheryName
	h.Common.Common.ServiceName = testHatcheryName
	h.Config.OSArch = []string{"darwin/arm64"}
	h.Config.API.HTTP.URL = "https://cds.example.org"
	h.Config.applyDefaults()
	h.Common.Common.PrivateKey = key
	var err error
	h.signer, err = jws.NewSigner(key)
	require.NoError(t, err)
	for _, f := range fakes {
		e, err := newEndpoint(EndpointConfig{URL: f.srv.URL, CertFingerprint: certFingerprint(f.srv.Certificate()), Audience: f.audience})
		require.NoError(t, err)
		h.endpoints = append(h.endpoints, e)
	}
	return h
}

func spawnArgs(spec sdk.V2WorkerModelVMSpec) hatchery.SpawnArguments {
	return hatchery.SpawnArguments{
		WorkerName:  "worker-1",
		WorkerToken: "secret-worker-token",
		Model: sdk.WorkerStarterWorkerModel{
			ModelV2: &sdk.V2WorkerModel{Name: "macos", Type: sdk.WorkerModelTypeVM, OSArch: "darwin/arm64"},
			VMSpec:  spec,
		},
	}
}

// tart-api authenticates the hatchery by a PS512 token signed with the
// hatchery key, bound to one Mac by its audience, short-lived, and accepted
// once: each request carries a fresh one.
func TestTokenClaims(t *testing.T) {
	key := newTestKey(t)
	f := newFakeTartAPI(t, key, "tart-api-mac-1")
	h := newTestHatchery(t, key, f)

	_, err := h.status(context.TODO(), h.endpoints[0])
	require.NoError(t, err)
	_, err = h.status(context.TODO(), h.endpoints[0])
	require.NoError(t, err)

	require.Len(t, f.tokens, 2)
	jtis := map[string]bool{}
	for _, token := range f.tokens {
		object, err := jose.ParseSigned(token)
		require.NoError(t, err)
		require.Equal(t, "PS512", object.Signatures[0].Header.Algorithm)

		var claims struct {
			Iss string `json:"iss"`
			Aud string `json:"aud"`
			Iat int64  `json:"iat"`
			Exp int64  `json:"exp"`
			Jti string `json:"jti"`
		}
		require.NoError(t, jws.Verify(&key.PublicKey, token, &claims))
		require.Equal(t, testHatcheryName, claims.Iss)
		require.Equal(t, "tart-api-mac-1", claims.Aud)
		require.Equal(t, int64(30), claims.Exp-claims.Iat)
		require.InDelta(t, time.Now().Unix(), claims.Iat, 5)
		require.NotEmpty(t, claims.Jti)
		jtis[claims.Jti] = true
	}
	require.Len(t, jtis, 2, "tart-api accepts a jti once")
}

// The certificate of tart-api is self-signed: the hatchery trusts it for its
// fingerprint only, so a server with another certificate is refused before
// it gets a token.
func TestEndpointPinsTheCertificate(t *testing.T) {
	key := newTestKey(t)
	mac := newFakeTartAPI(t, key, "tart-api-mac-1")
	h := newTestHatchery(t, key)

	e, err := newEndpoint(EndpointConfig{URL: mac.srv.URL, CertFingerprint: strings.Repeat("ab", 32), Audience: "tart-api-mac-1"})
	require.NoError(t, err)
	_, err = h.status(context.TODO(), e)
	require.Error(t, err)
	require.Contains(t, err.Error(), "fingerprint")
	require.Empty(t, mac.tokens, "no token is sent to a server that is not pinned")

	// The fingerprint as openssl prints it
	sum := sha256.Sum256(mac.srv.Certificate().Raw)
	var parts []string
	for _, b := range sum {
		parts = append(parts, fmt.Sprintf("%02X", b))
	}
	e, err = newEndpoint(EndpointConfig{URL: mac.srv.URL, CertFingerprint: strings.Join(parts, ":"), Audience: "tart-api-mac-1"})
	require.NoError(t, err)
	_, err = h.status(context.TODO(), e)
	require.NoError(t, err)
}

func TestParseFingerprint(t *testing.T) {
	lower := strings.Repeat("ab", 32)
	want, err := parseFingerprint(lower)
	require.NoError(t, err)

	for _, s := range []string{strings.ToUpper(lower), strings.TrimSuffix(strings.Repeat("AB:", 32), ":"), " " + lower + " "} {
		got, err := parseFingerprint(s)
		require.NoError(t, err, s)
		require.Equal(t, want, got)
	}
	for _, s := range []string{"", strings.Repeat("ab", 20), strings.Repeat("zz", 32)} {
		_, err := parseFingerprint(s)
		require.Error(t, err, s)
	}
}

// A Mac whose last slot was taken since its status answers 503: the VM goes
// to the next Mac with room, the emptiest first.
func TestSpawnWorkerFailsOverOn503(t *testing.T) {
	key := newTestKey(t)
	full := newFakeTartAPI(t, key, "tart-api-mac-1")
	full.postStatus = http.StatusServiceUnavailable
	busy := newFakeTartAPI(t, key, "tart-api-mac-2")
	busy.runningVMs = 1
	h := newTestHatchery(t, key, busy, full)

	require.NoError(t, h.SpawnWorker(context.TODO(), spawnArgs(sdk.V2WorkerModelVMSpec{Image: "ghcr.io/org/macos:latest"})))
	require.Empty(t, full.created)
	require.Len(t, busy.created, 1)

	req := busy.created[0]
	require.Equal(t, "worker-1", req.Name)
	require.Equal(t, "ghcr.io/org/macos:latest", req.Image)
	require.Equal(t, 6, req.CPU)
	require.Equal(t, 16384, req.MemoryMiB)
	require.Equal(t, []string{"/bin/sh", "-c"}, req.Command.Argv[:2])
}

// The worker token reaches the guest on the standard input of the command:
// tart-api does not log stdin, and the arguments of a process are readable by
// any user of the guest.
func TestSpawnWorkerKeepsTheTokenOutOfTheArguments(t *testing.T) {
	key := newTestKey(t)
	f := newFakeTartAPI(t, key, "tart-api-mac-1")
	h := newTestHatchery(t, key, f)

	require.NoError(t, h.SpawnWorker(context.TODO(), spawnArgs(sdk.V2WorkerModelVMSpec{Image: "macos"})))
	req := f.created[0]
	require.NotContains(t, strings.Join(req.Command.Argv, " "), "secret-worker-token")

	stdin, err := base64.StdEncoding.DecodeString(req.Command.Stdin)
	require.NoError(t, err)
	require.True(t, strings.HasSuffix(string(stdin), "\n"), "the script reads the configuration with read, which needs a line")
	config, err := base64.StdEncoding.DecodeString(strings.TrimSuffix(string(stdin), "\n"))
	require.NoError(t, err)
	require.Contains(t, string(config), "secret-worker-token")
}

// When no Mac has room, the job goes back to the queue without counting as a
// failed attempt: it waits for a slot instead of failing.
func TestSpawnWorkerWithoutRoomRequeuesTheJob(t *testing.T) {
	key := newTestKey(t)
	f := newFakeTartAPI(t, key, "tart-api-mac-1")
	f.runningVMs = 2
	h := newTestHatchery(t, key, f)

	err := h.SpawnWorker(context.TODO(), spawnArgs(sdk.V2WorkerModelVMSpec{Image: "macos"}))
	require.True(t, sdk.ErrorIs(err, sdk.ErrServiceUnavailable), "%v", err)
	require.Empty(t, f.created)
}

// An image on none of the Macs will not appear by waiting: the job counts a
// failed attempt, and the error names the image, so that the job fails with a
// reason after too many attempts.
func TestSpawnWorkerUnknownImage(t *testing.T) {
	key := newTestKey(t)
	f := newFakeTartAPI(t, key, "tart-api-mac-1")
	f.postStatus = http.StatusUnprocessableEntity
	h := newTestHatchery(t, key, f)

	err := h.SpawnWorker(context.TODO(), spawnArgs(sdk.V2WorkerModelVMSpec{Image: "ghcr.io/org/missing:latest"}))
	require.Error(t, err)
	require.False(t, sdk.ErrorIs(err, sdk.ErrServiceUnavailable))
	require.Contains(t, sdk.ExtractHTTPError(err).Error(), "ghcr.io/org/missing:latest")

	// The image may be on a Mac that refused the VM for lack of room: wait for it
	full := newFakeTartAPI(t, key, "tart-api-mac-2")
	full.postStatus = http.StatusServiceUnavailable
	h = newTestHatchery(t, key, f, full)
	err = h.SpawnWorker(context.TODO(), spawnArgs(sdk.V2WorkerModelVMSpec{Image: "ghcr.io/org/missing:latest"}))
	require.True(t, sdk.ErrorIs(err, sdk.ErrServiceUnavailable), "%v", err)
}

// runs-on.flavor wins over the model flavor; an unknown flavor runs the job
// with the default flavor instead of leaving it in the queue
func TestSpawnWorkerFlavor(t *testing.T) {
	key := newTestKey(t)
	f := newFakeTartAPI(t, key, "tart-api-mac-1")
	f.maxVMs = 10
	h := newTestHatchery(t, key, f)

	args := spawnArgs(sdk.V2WorkerModelVMSpec{Image: "macos", Flavor: "macos-m"})
	args.Model.Flavor = "macos-l"
	require.NoError(t, h.SpawnWorker(context.TODO(), args))
	require.Equal(t, 8, f.created[0].CPU)
	require.Equal(t, 22528, f.created[0].MemoryMiB)

	args = spawnArgs(sdk.V2WorkerModelVMSpec{Image: "macos"})
	args.WorkerName = "worker-2"
	args.Model.Flavor = "macos-xxl"
	require.NoError(t, h.SpawnWorker(context.TODO(), args))
	require.Equal(t, 6, f.created[1].CPU)

	flavor, requested, fallback := h.Config.workerFlavor(args.Model, nil)
	require.True(t, fallback)
	require.Equal(t, "macos-xxl", requested)
	require.Equal(t, "macos-m", flavor.Name)
}

// Job services need a docker engine the guest does not have
func TestSpawnWorkerRefusesServices(t *testing.T) {
	key := newTestKey(t)
	f := newFakeTartAPI(t, key, "tart-api-mac-1")
	h := newTestHatchery(t, key, f)

	args := spawnArgs(sdk.V2WorkerModelVMSpec{Image: "macos"})
	args.Services = map[string]sdk.V2JobService{"pg": {}}
	require.Error(t, h.SpawnWorker(context.TODO(), args))
	require.Empty(t, f.created)
}

// tart-api refuses a name outside ^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$; the
// VM is named after the worker, so every CDS worker name must match
func TestWorkerNamesMatchTheTartAPIRule(t *testing.T) {
	rule := regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
	for i := 0; i < 1000; i++ {
		name := namesgenerator.GenerateWorkerName("")
		require.Regexp(t, rule, name)
	}
}

func TestWorkerScript(t *testing.T) {
	script, err := workerScript(workerruntime.WorkerConfig{APIEndpoint: "https://cds.example.org"}, "darwin/arm64")
	require.NoError(t, err)
	require.Contains(t, script, `"https://cds.example.org/download/worker/darwin/arm64"`)
	require.NotContains(t, script, " -k ")
	require.Contains(t, script, "read -r CDS_CONFIG")

	script, err = workerScript(workerruntime.WorkerConfig{APIEndpoint: "https://cds.example.org", APIEndpointInsecure: true}, "darwin/arm64")
	require.NoError(t, err)
	require.Contains(t, script, "curl -fsSL -k ")
}

// A Mac that does not answer has no room; one Mac with room is enough
func TestCanAllocateResources(t *testing.T) {
	key := newTestKey(t)
	full := newFakeTartAPI(t, key, "tart-api-mac-1")
	full.runningVMs = 2
	free := newFakeTartAPI(t, key, "tart-api-mac-2")
	down := newFakeTartAPI(t, key, "tart-api-mac-3")
	down.srv.Close()

	can, err := newTestHatchery(t, key, full, down).CanAllocateResources(context.TODO(), sdk.WorkerStarterWorkerModel{}, "job", nil)
	require.NoError(t, err)
	require.False(t, can)

	can, err = newTestHatchery(t, key, full, down, free).CanAllocateResources(context.TODO(), sdk.WorkerStarterWorkerModel{}, "job", nil)
	require.NoError(t, err)
	require.True(t, can)
}

// /mon/status backs the liveness probe and the heartbeat: it must not call
// the Macs, so that a Mac down never restarts the hatchery
func TestStatusDoesNotCallTheMacs(t *testing.T) {
	key := newTestKey(t)
	up := newFakeTartAPI(t, key, "tart-api-mac-1")
	down := newFakeTartAPI(t, key, "tart-api-mac-2")
	down.srv.Close()

	m := newTestHatchery(t, key, up, down).Status(context.TODO())
	require.Equal(t, http.StatusOK, m.HTTPStatusCode())
	up.mu.Lock()
	defer up.mu.Unlock()
	require.Empty(t, up.tokens, "/mon/status called tart-api")
}

// A monitoring probe watches /mon/tart-api: a Mac that does not answer must
// make it answer 503, while the Macs that answer stay OK
func TestTartAPIStatusAlertsOnAnUnreachableMac(t *testing.T) {
	key := newTestKey(t)
	up := newFakeTartAPI(t, key, "tart-api-mac-1")
	get := func(h *HatcheryTart) (int, sdk.MonitoringStatus) {
		w := httptest.NewRecorder()
		require.NoError(t, h.getTartAPIStatusHandler()(context.TODO(), w, httptest.NewRequest(http.MethodGet, "/mon/tart-api", nil)))
		var m sdk.MonitoringStatus
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &m))
		return w.Code, m
	}

	code, _ := get(newTestHatchery(t, key, up))
	require.Equal(t, http.StatusOK, code)

	down := newFakeTartAPI(t, key, "tart-api-mac-2")
	down.srv.Close()
	code, m := get(newTestHatchery(t, key, up, down))
	require.Equal(t, http.StatusServiceUnavailable, code)
	statuses := map[string]string{}
	for _, l := range m.Lines {
		if l.Component == up.audience || l.Component == down.audience {
			statuses[l.Component] = l.Status
		}
		// The route may be exposed: it must not publish the address of a Mac
		require.NotContains(t, l.Component+l.Value, "127.0.0.1")
	}
	require.Equal(t, map[string]string{up.audience: sdk.MonitoringStatusOK, down.audience: sdk.MonitoringStatusAlert}, statuses)
}

// The capacity page shows each Mac with its VM slots: a full Mac must read as
// full, and a Mac that does not answer must not show as an empty one
func TestResourceCapacity(t *testing.T) {
	key := newTestKey(t)
	full := newFakeTartAPI(t, key, "tart-api-mac-1")
	full.runningVMs = 2
	free := newFakeTartAPI(t, key, "tart-api-mac-2")
	down := newFakeTartAPI(t, key, "tart-api-mac-3")
	down.srv.Close()

	c, err := newTestHatchery(t, key, full, down, free).ResourceCapacity(context.TODO())
	require.NoError(t, err)
	require.Equal(t, sdk.HatcheryCapacityByEngine, c.GroupedBy)
	require.Equal(t, []sdk.HatcheryCapacityGroup{
		{Name: "tart-api-mac-1", Max: 2, Counts: map[string]int64{sdk.HatcheryCapacityWorker: 2}},
		{Name: "tart-api-mac-2", Max: 2, Counts: map[string]int64{sdk.HatcheryCapacityWorker: 0}},
	}, c.Groups)
}

// With a Mac that does not answer, the list is partial: the hatchery must not
// take the registered workers of that Mac for workers without VM
func TestWorkersStarted(t *testing.T) {
	key := newTestKey(t)
	a := newFakeTartAPI(t, key, "tart-api-mac-1")
	a.vms = []tartVM{{Name: "worker-a", State: vmStateRunning}}
	b := newFakeTartAPI(t, key, "tart-api-mac-2")
	b.vms = []tartVM{{Name: "worker-b", State: vmStateBooting}}

	workers, err := newTestHatchery(t, key, a, b).WorkersStarted(context.TODO())
	require.NoError(t, err)
	require.Equal(t, []string{"worker-a", "worker-b"}, workers)

	down := newFakeTartAPI(t, key, "tart-api-mac-3")
	down.srv.Close()
	workers, err = newTestHatchery(t, key, a, down).WorkersStarted(context.TODO())
	require.True(t, errors.Is(err, hatchery.ErrIncompleteWorkersStarted), "%v", err)
	require.Equal(t, []string{"worker-a"}, workers)
}

func TestAwolDecision(t *testing.T) {
	now := time.Now()
	timeout := 10 * time.Minute
	young := now.Add(-time.Minute)
	old := now.Add(-time.Hour)

	tests := []struct {
		name   string
		vm     tartVM
		worker sdk.PoolWorker
		delete bool
	}{
		{name: "registered worker", vm: tartVM{State: vmStateRunning, CreatedAt: old}, worker: &sdk.V2Worker{Status: sdk.StatusBuilding}, delete: false},
		{name: "disabled worker", vm: tartVM{State: vmStateRunning, CreatedAt: young}, worker: &sdk.V2Worker{Status: sdk.StatusDisabled}, delete: true},
		{name: "booting VM", vm: tartVM{State: vmStateBooting, CreatedAt: young}, delete: false},
		{name: "worker never registered", vm: tartVM{State: vmStateRunning, CreatedAt: old}, delete: true},
		{name: "VM left by an earlier failure", vm: tartVM{State: "stopped", CreatedAt: young}, delete: true},
		{name: "VM being deleted", vm: tartVM{State: vmStateStopping, CreatedAt: old}, delete: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, _ := awolDecision(tt.vm, tt.worker, now, timeout)
			require.Equal(t, tt.delete, got)
		})
	}
}

// The hatchery keeps no state: after a restart it finds its VMs on the Macs,
// and deletes those without a worker
func TestKillAwolWorkers(t *testing.T) {
	key := newTestKey(t)
	f := newFakeTartAPI(t, key, "tart-api-mac-1")
	f.vms = []tartVM{
		{Name: "booting", State: vmStateBooting, CreatedAt: time.Now()},
		{Name: "never-registered", State: vmStateRunning, CreatedAt: time.Now().Add(-time.Hour)},
		{Name: "leftover", State: "stopped", CreatedAt: time.Now()},
		{Name: "stopping", State: vmStateStopping, CreatedAt: time.Now().Add(-time.Hour)},
	}
	h := newTestHatchery(t, key, f)

	require.NoError(t, h.killAwolWorkers(context.TODO()))
	require.Equal(t, []string{"never-registered", "leftover"}, f.deleted)
}

func TestCheckConfiguration(t *testing.T) {
	valid := func() HatcheryConfiguration {
		var c HatcheryConfiguration
		c.Name = testHatcheryName
		c.API.HTTP.URL = "https://cds.example.org"
		c.API.TokenV2 = "token"
		c.Provision.MaxWorker = 2
		c.Provision.MaxConcurrentProvisioning = 2
		c.Endpoints = []EndpointConfig{{URL: "https://mac-1.example.org:8443", CertFingerprint: strings.Repeat("ab", 32), Audience: "tart-api-mac-1"}}
		return c
	}
	h := New()
	require.NoError(t, h.CheckConfiguration(valid()))

	invalid := map[string]func(c *HatcheryConfiguration){
		"v2 only":            func(c *HatcheryConfiguration) { c.API.TokenV2 = ""; c.API.Token = "v1" },
		"no endpoint":        func(c *HatcheryConfiguration) { c.Endpoints = nil },
		"plain http":         func(c *HatcheryConfiguration) { c.Endpoints[0].URL = "http://mac-1.example.org:8443" },
		"no fingerprint":     func(c *HatcheryConfiguration) { c.Endpoints[0].CertFingerprint = "" },
		"no audience":        func(c *HatcheryConfiguration) { c.Endpoints[0].Audience = "" },
		"unknown default":    func(c *HatcheryConfiguration) { c.DefaultFlavor = "macos-xxl" },
		"flavor without cpu": func(c *HatcheryConfiguration) { c.Flavors = []FlavorConfig{{Name: "macos-m", MemoryMiB: 1024}} },
	}
	for name, mutate := range invalid {
		c := valid()
		mutate(&c)
		require.Error(t, h.CheckConfiguration(c), name)
	}
}
