# Hatchery Tart

The tart hatchery runs each CDS v2 job in its own macOS virtual machine on an
Apple Silicon Mac. It handles the worker models of type `vm` whose `osarch`
is one of its `osArch`, `darwin/arm64` by default.

## What runs where

* The hatchery runs anywhere the CDS API is reachable, typically in
  Kubernetes. It does not run Tart.
* Each Mac runs [Tart](https://tart.run) and **tart-api**, a small HTTPS
  service that clones, boots and deletes Tart VMs on behalf of its callers.
  tart-api has its own repository.
* The CDS worker runs in the VM. It downloads itself from the CDS API and
  talks to the API and the CDN directly: the VMs must reach both, HTTP and
  TCP (logs).

One hatchery drives one or more Macs, its `endpoints`. Several hatcheries may
share a Mac: tart-api scopes the VMs by caller.

## How a worker starts

For a job, the hatchery:

1. resolves the flavor of the VM (see [Flavors](#flavors));
2. asks every Mac for its status (`GET /v1/status`) and tries the Macs with a
   free VM slot, the emptiest first;
3. asks the Mac for a VM (`POST /v1/vms`) named after the worker, from the
   image of the worker model, with the CPUs and memory of the flavor, running
   `/bin/sh -c <script>`. The script reads the worker configuration on its
   standard input, downloads the worker from the CDS API
   (`/download/worker/darwin/arm64`) and runs it. The worker token is only in
   the standard input, never on a command line.

tart-api answers at once. It clones the image, boots the VM, waits for the
Tart guest agent, runs the command, and deletes the VM when the command
exits, that is when the worker ends.

When the Mac answers:

* `503`: another VM took its last slot. The hatchery tries the next Mac.
  When no Mac has room or answers, the job goes back to the queue without
  counting as a failed attempt.
* `422`: the image is not on that Mac (tart-api never pulls an image). The
  hatchery tries the next Mac. When the image is on none of the Macs that
  answered, the job counts a failed attempt and shows an error naming the
  image; it fails after too many attempts.

The hatchery keeps no state. Every 30 seconds it lists its VMs on every Mac
(`GET /v1/vms`) and deletes (`DELETE /v1/vms/{name}`) the VMs whose worker is
disabled, the VMs whose worker did not register within `registrationTimeout`,
and the VMs left on a Mac by an earlier failure. A VM whose worker is
registered is kept, so a job survives a restart of the hatchery.

The hatchery takes a job only when a Mac has a free slot. tart-api counts
every running VM of its Mac, including VMs it did not start, and never runs
more than its `max_vms` (2 at most: the macOS licence allows two macOS guests
per Mac).

## Authentication

Every request carries a fresh token: a compact JWS signed **PS512** with the
RSA key of the hatchery (`commonConfiguration.rsaPrivateKey`), with the claims:

| Claim | Value                                               |
|-------|-----------------------------------------------------|
| `iss` | the hatchery name                                   |
| `aud` | the `audience` of the endpoint                      |
| `iat` | now                                                 |
| `exp` | now + 30 s                                          |
| `jti` | a random UUID: tart-api accepts a token once        |

tart-api knows each hatchery as an issuer: its name, as in
`commonConfiguration.name`, and its public key. It only holds public keys.

## Certificate pinning

tart-api speaks TLS 1.3 only, with a self-signed certificate. The hatchery
does not use the system roots nor check the host name: it accepts exactly the
certificate whose SHA-256 fingerprint is the `certFingerprint` of the
endpoint, and nothing else. A new certificate on a Mac needs its new
fingerprint in the hatchery configuration.

## Flavors

A flavor is a VM size: CPUs and memory. A VM gets:

1. the job flavor, `runs-on.flavor`;
2. else the worker model flavor, `spec.flavor`;
3. else the hatchery `defaultFlavor`.

An unknown flavor does not block the job: the VM gets the default flavor, and
both the hatchery log and the job say which flavor was asked for and which
was used.

Without `flavors` in the configuration, the hatchery uses these, sized for a
Mac with 18 cores and 48 GB running 2 VMs:

| Flavor    | CPUs | Memory (MiB) |
|-----------|------|--------------|
| `macos-m` | 6    | 16384        |
| `macos-l` | 8    | 22528        |

Two `macos-l` VMs leave 2 cores and 4 GB to the Mac. Flavor names follow the
`<family>-<size>` convention.

## Worker model

```yaml
# .cds/worker-models/macos-xcode.yml
name: macos-xcode
osarch: darwin/arm64
type: vm
spec:
  image: ghcr.io/cirruslabs/macos-tahoe-xcode:latest
  flavor: macos-m # optional
```

`spec.image` must be in the local Tart cache of the Macs (`tart pull`), and in
the allowlist of tart-api if it has one. It can use the git context of the
worker model (`${{ git.ref_name }}`).

The `vm` type is not tied to macOS: the OS is the `osarch` of the model, and
the API only sends a hatchery the jobs of its region, model type and osarch.

The image needs the Tart guest agent and a user logged in automatically (the
worker runs as that user), `curl` and `/bin/sh`, and what the jobs need. The
`macos-*` images published by the Tart project have them. No SSH server and
no credentials are needed.

Job services are not supported: a job with services is refused.

## Health

* `/mon/tart-api` checks every Mac (`GET /v1/status`): one line per Mac, named
  by its `audience`, with its VM count. It answers 503 as soon as a Mac does
  not answer: it is the route for a monitoring probe.
* `/mon/status` backs the liveness probe and the heartbeat. It does not call
  the Macs, so a Mac down never restarts the hatchery.
* The capacity report has one group per Mac: its VM slots and running VMs.

## Configuration

`engine config new hatchery:tart` writes a commented configuration. The
settings of this hatchery:

| Setting                      | Meaning                                                              |
|------------------------------|----------------------------------------------------------------------|
| `endpoints[].url`            | URL of the tart-api of a Mac                                         |
| `endpoints[].certFingerprint`| SHA-256 fingerprint of its certificate (see [Certificate pinning](#certificate-pinning)) |
| `endpoints[].audience`       | `aud` of the tokens for this Mac, as configured in its tart-api      |
| `flavors[]`                  | `name`, `cpu`, `memoryMiB` (see [Flavors](#flavors))                 |
| `defaultFlavor`              | flavor of the VMs that ask for none or for an unknown one           |
| `registrationTimeout`        | seconds after which a VM whose worker is not registered is deleted  |

`provision.workerApiHttp.url` and `provision.workerCdn` give the addresses of
the API and the CDN as seen from the VMs, when they differ from the
hatchery's.
