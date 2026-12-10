package tart

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"gopkg.in/square/go-jose.v2"

	"github.com/ovh/cds/sdk"
	"github.com/ovh/cds/sdk/jws"
)

// tokenLifetime is the lifetime of the token of a request; tart-api refuses
// more than 60 s
const tokenLifetime = 30 * time.Second

// endpoint is the tart-api server of one Mac
type endpoint struct {
	url      string
	audience string
	client   *http.Client
}

// newEndpoint returns an endpoint whose TLS connections only accept the
// certificate of the configured fingerprint: tart-api has a self-signed
// certificate, so neither the system roots nor the host name say anything.
func newEndpoint(cfg EndpointConfig) (*endpoint, error) {
	fingerprint, err := parseFingerprint(cfg.CertFingerprint)
	if err != nil {
		return nil, err
	}
	transport := &http.Transport{
		TLSClientConfig: &tls.Config{
			MinVersion: tls.VersionTLS13,
			// The chain and the host name are not checked: VerifyConnection
			// checks the certificate itself
			InsecureSkipVerify: true,
			VerifyConnection: func(cs tls.ConnectionState) error {
				if len(cs.PeerCertificates) == 0 {
					return errors.New("tart-api sent no certificate")
				}
				sum := sha256.Sum256(cs.PeerCertificates[0].Raw)
				if !bytes.Equal(sum[:], fingerprint) {
					return fmt.Errorf("the certificate of tart-api has the fingerprint %X, not the configured one", sum)
				}
				return nil
			},
		},
	}
	return &endpoint{
		url:      strings.TrimSuffix(cfg.URL, "/"),
		audience: cfg.Audience,
		client:   &http.Client{Transport: transport, Timeout: 30 * time.Second},
	}, nil
}

// parseFingerprint reads a SHA-256 fingerprint in hex, with or without
// colons, in any case, as openssl and other tools print it
func parseFingerprint(s string) ([]byte, error) {
	b, err := hex.DecodeString(strings.ReplaceAll(strings.TrimSpace(s), ":", ""))
	if err != nil || len(b) != sha256.Size {
		return nil, fmt.Errorf("invalid certificate fingerprint %q: want the SHA-256 of the certificate in hex", s)
	}
	return b, nil
}

// newToken returns the token of one request: tart-api accepts a token once
func newToken(signer jose.Signer, issuer, audience string, now time.Time) (string, error) {
	return jws.Sign(signer, map[string]interface{}{
		"iss": issuer,
		"aud": audience,
		"iat": now.Unix(),
		"exp": now.Add(tokenLifetime).Unix(),
		"jti": sdk.UUID(),
	})
}

// apiError is an error answered by tart-api
type apiError struct {
	Status  int    `json:"-"`
	Code    string `json:"error"`
	Message string `json:"message"`
}

func (e *apiError) Error() string {
	return fmt.Sprintf("tart-api answered %d %s: %s", e.Status, e.Code, e.Message)
}

func isAPIError(err error, status int) bool {
	var apiErr *apiError
	return errors.As(err, &apiErr) && apiErr.Status == status
}

type tartStatus struct {
	MaxVMs     int  `json:"max_vms"`
	RunningVMs int  `json:"running_vms"`
	Stale      bool `json:"stale"`
}

func (s tartStatus) free() int {
	return s.MaxVMs - s.RunningVMs
}

// tartVM is a VM of the hatchery on a Mac. State is creating, booting,
// running or stopping, or the Tart state of a VM left by an earlier failure.
type tartVM struct {
	Name      string    `json:"name"`
	Image     string    `json:"image"`
	State     string    `json:"state"`
	CPU       int       `json:"cpu"`
	MemoryMiB int       `json:"memory_mib"`
	CreatedAt time.Time `json:"created_at"`
}

type createVMRequest struct {
	Name      string    `json:"name"`
	Image     string    `json:"image"`
	CPU       int       `json:"cpu,omitempty"`
	MemoryMiB int       `json:"memory_mib,omitempty"`
	Command   vmCommand `json:"command"`
}

type vmCommand struct {
	Argv []string `json:"argv"`
	// Stdin is base64
	Stdin string `json:"stdin,omitempty"`
}

func (h *HatcheryTart) do(ctx context.Context, e *endpoint, method, path string, in, out interface{}) error {
	token, err := newToken(h.signer, h.Config.Name, e.audience, time.Now())
	if err != nil {
		return err
	}
	var body io.Reader
	if in != nil {
		btes, err := json.Marshal(in)
		if err != nil {
			return sdk.WithStack(err)
		}
		body = bytes.NewReader(btes)
	}
	req, err := http.NewRequestWithContext(ctx, method, e.url+path, body)
	if err != nil {
		return sdk.WithStack(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := e.client.Do(req)
	if err != nil {
		return fmt.Errorf("tart-api %s: %v", e.url, err)
	}
	defer resp.Body.Close() // nolint

	if resp.StatusCode >= 300 {
		apiErr := &apiError{Status: resp.StatusCode}
		_ = json.NewDecoder(io.LimitReader(resp.Body, 64*1024)).Decode(apiErr)
		return apiErr
	}
	if out == nil {
		return nil
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return fmt.Errorf("tart-api %s: cannot read the answer of %s %s: %v", e.url, method, path, err)
	}
	return nil
}

func (h *HatcheryTart) status(ctx context.Context, e *endpoint) (tartStatus, error) {
	var s tartStatus
	err := h.do(ctx, e, http.MethodGet, "/v1/status", nil, &s)
	return s, err
}

func (h *HatcheryTart) listVMs(ctx context.Context, e *endpoint) ([]tartVM, error) {
	var vms []tartVM
	err := h.do(ctx, e, http.MethodGet, "/v1/vms", nil, &vms)
	return vms, err
}

func (h *HatcheryTart) createVM(ctx context.Context, e *endpoint, req createVMRequest) error {
	return h.do(ctx, e, http.MethodPost, "/v1/vms", req, nil)
}

// deleteVM asks tart-api to stop and delete a VM; a VM already gone is not an error
func (h *HatcheryTart) deleteVM(ctx context.Context, e *endpoint, name string) error {
	err := h.do(ctx, e, http.MethodDelete, "/v1/vms/"+url.PathEscape(name), nil, nil)
	if isAPIError(err, http.StatusNotFound) {
		return nil
	}
	return err
}
