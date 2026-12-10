# Hatchery Tart

The tart hatchery runs each CDS v2 job in its own macOS virtual machine on an
Apple Silicon Mac. It handles the worker models of type `vm` whose `osarch`
is one of its `osArch`, `darwin/arm64` by default.

## What runs where

* The hatchery runs anywhere the CDS API is reachable, typically in
  Kubernetes. It does not run Tart.
* Each Mac runs [Tart](https://tart.run) and **tart-api**, a small HTTPS
  service that clones, boots and deletes Tart VMs on behalf of its callers.
  tart-api has its own repository, with its API contract, its configuration
  and an Ansible playbook to deploy it: install it from there.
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

On the Mac, tart-api must know the hatchery as an issuer: its name, as in
`commonConfiguration.name`, and its public key. Export the public key from the
private key of the configuration:

```bash
openssl rsa -in hatchery.key -pubout -out my-mac-hatchery.pub.pem
```

## Certificate pinning

tart-api speaks TLS 1.3 only, with a self-signed certificate. The hatchery
does not use the system roots nor check the host name: it accepts exactly the
certificate whose SHA-256 fingerprint is the `certFingerprint` of the
endpoint, and nothing else. Read the fingerprint on the Mac:

```bash
openssl x509 -in cert.pem -noout -fingerprint -sha256
```

The fingerprint is accepted in hex, with or without colons, in any case. A
new certificate on the Mac needs the new fingerprint in the hatchery
configuration.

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

## Configuration

Generate a configuration with `engine config new hatchery:tart`, then set at
least:

```toml
[hatchery.tart]
  defaultFlavor = "macos-m"
  # Delete a VM whose worker is not registered after this delay (seconds)
  registrationTimeout = 600

  [[hatchery.tart.endpoints]]
    url = "https://mac-1.example.org:8443"
    certFingerprint = "<SHA-256 fingerprint of the tart-api certificate>"
    audience = "tart-api-mac-1"

  [[hatchery.tart.endpoints]]
    url = "https://mac-2.example.org:8443"
    certFingerprint = "<SHA-256 fingerprint of the tart-api certificate>"
    audience = "tart-api-mac-2"

  [hatchery.tart.commonConfiguration]
    name = "my-mac-hatchery"
    osArch = ["darwin/arm64"]
    rsaPrivateKey = "<PEM of the hatchery RSA key>"

    [hatchery.tart.commonConfiguration.api]
      tokenV2 = "<token of the hatchery consumer>"
      [hatchery.tart.commonConfiguration.api.http]
        url = "https://cds-api.example.org"

    [hatchery.tart.commonConfiguration.provision]
      # 2 VMs per Mac
      maxWorker = 4
      maxConcurrentProvisioning = 4
      region = "macos"
```

Set `provision.workerApiHttp.url` and `provision.workerCdn` when the VMs reach
the API or the CDN by another address than the hatchery.

## End-to-end check

1. Deploy tart-api on a Mac from its repository, with the hatchery as an
   issuer, and pull the image on the Mac.
2. Create the region, the hatchery and its permission on CDS, as an
   administrator:

   ```bash
   cdsctl experimental region add macos
   cdsctl experimental hatchery add my-mac-hatchery   # prints the tokenV2
   cdsctl experimental rbac import hatchery-permission.yml
   ```

   with `hatchery-permission.yml`:

   ```yaml
   name: my-mac-hatchery
   hatcheries:
     - role: start-worker
       region: macos
       hatchery: my-mac-hatchery
   regions:
     - role: execute
       region: macos
       all_users: true
   ```

3. Check that the API serves the `darwin/arm64` worker:
   `curl -fsI https://cds-api.example.org/download/worker/darwin/arm64`
   answers 200. The API serves `<api.download.directory>/cds-worker-darwin-arm64`,
   or downloads the GitHub release of its own version when that file is
   missing: with a development build of the API, put a worker built from the
   same commit there.
4. Start the hatchery with the configuration above:
   `engine start hatchery:tart --config hatchery.toml`. Its `/mon/tart-api`
   shows one line per Mac, with its VM count, and answers 503 when a Mac does
   not answer: point a monitoring probe at it. `/mon/status`, which backs the
   liveness probe and the heartbeat, does not call the Macs.
5. In a repository analysed by CDS, add the worker model above and a workflow:

   ```yaml
   # .cds/workflows/macos.yml
   name: macos
   jobs:
     hello:
       region: macos
       runs-on: macos-xcode
       steps:
         - run: |
             sw_vers
             uname -m
   ```

6. Run the workflow. Expect: the VM in `GET /v1/vms` of the Mac, the worker
   registered, the step logs with the output of `sw_vers`, the final status of
   the job, and the VM gone from the Mac shortly after.
