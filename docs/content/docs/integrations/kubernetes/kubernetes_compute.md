---
title: Kubernetes Compute
main_menu: true
card: 
  name: compute
---

![Hatchery Kubernetes](/images/hatchery.kubernetes.png)

The Kubernetes integration have to be configured by CDS administrator.

This integration allows you to run the Kubernetes [Hatchery]({{<relref "/docs/components/hatchery/_index.md">}}) to start CDS Workers.

As an end-users, this integration allows:

 - to use [Worker Models]({{<relref "/docs/concepts/worker-model/_index.md">}}) of type "Docker"
 - to use Service Prerequisite on your [CDS Jobs]({{<relref "/docs/concepts/job.md">}}).

## Start Kubernetes hatchery

Generate a token:

```bash
$ cdsctl consumer new me \
--scopes=Hatchery,RunExecution,Service,WorkerModel \
--name="hatchery.kubernetes" \
--description="Consumer token for kubernetes hatchery" \
--groups="" \
--no-interactive

Builtin consumer successfully created, use the following token to sign in:
xxxxxxxx.xxxxxxx.4Bd9XJMIWrfe8Lwb-Au68TKUqflPorY2Fmcuw5vIoUs5gQyCLuxxxxxxxxxxxxxx
```

Edit the section `hatchery.kubernetes` in the [CDS Configuration]({{< relref "/hosting/configuration.md">}}) file.
The token have to be set on the key `hatchery.kubernetes.commonConfiguration.api.http.token`.

Then start hatchery:

```bash
engine start hatchery:kubernetes --config config.toml
```

This hatchery will spawn `Pods` on Kubernetes in the default namespace or the specified namespace in your `config.toml`. Each pods is a CDS Worker, using the Worker Model of type 'docker'.

## Worker security contexts

The hatchery's own pod settings do not carry over to the pods it creates.
Use `workerPodSecurityContext` for pod-wide settings and `workerContainerSecurityContext`
for settings shared by the worker and every job service. Both are optional.
If omitted, CDS leaves the corresponding security context unset.

For example, in a namespace enforcing the Restricted Pod Security Standard,
choose a UID supported by both the worker and its services. The default Linux
worker command downloads and runs `./worker` in the image's working directory.
Make sure the chosen UID can write and execute files there, or configure the
worker model to change to a suitable directory before downloading the binary.

```toml
[hatchery.kubernetes.workerPodSecurityContext]
runAsNonRoot = true
runAsUser = 10001

[hatchery.kubernetes.workerPodSecurityContext.seccompProfile]
type = "RuntimeDefault"

[hatchery.kubernetes.workerContainerSecurityContext]
allowPrivilegeEscalation = false

[hatchery.kubernetes.workerContainerSecurityContext.capabilities]
drop = ["ALL"]
```

The same settings can be supplied through environment variables. They override
the corresponding TOML values. Use a comma-separated list for capabilities.
If you set `workerPodSecurityContext.fsGroup` for volume access, its environment
variable is `CDS_HATCHERY_KUBERNETES_WORKERPODSECURITYCONTEXT_FSGROUP`.

```sh
export CDS_HATCHERY_KUBERNETES_WORKERPODSECURITYCONTEXT_RUNASNONROOT=true
export CDS_HATCHERY_KUBERNETES_WORKERPODSECURITYCONTEXT_RUNASUSER=10001
export CDS_HATCHERY_KUBERNETES_WORKERPODSECURITYCONTEXT_SECCOMPPROFILE_TYPE=RuntimeDefault
export CDS_HATCHERY_KUBERNETES_WORKERCONTAINERSECURITYCONTEXT_ALLOWPRIVILEGEESCALATION=false
export CDS_HATCHERY_KUBERNETES_WORKERCONTAINERSECURITYCONTEXT_CAPABILITIES_DROP=ALL
```
