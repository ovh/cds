---
title: Docker Swarm
main_menu: true
card: 
  name: compute
---

The Docker Swarm integration have to be configured by CDS administrator.

This integration allows you to run the Swarm [Hatchery]({{<relref "/docs/components/hatchery/_index.md">}}) to start CDS Workers.

As an end-users, this integration allows:

 - to use [Worker Models]({{<relref "/docs/concepts/worker-model/_index.md">}}) of type "Docker"
 - to use Service Prerequisite on your [CDS Jobs]({{<relref "/docs/concepts/job.md">}}).

## Start Swarm hatchery

Generate a token:

```bash
$ cdsctl consumer new me \
--scopes=Hatchery,RunExecution,Service,WorkerModel \
--name="hatchery.swarm" \
--description="Consumer token for swarm hatchery" \
--groups="" \
--no-interactive

Builtin consumer successfully created, use the following token to sign in:
xxxxxxxx.xxxxxxx.4Bd9XJMIWrfe8Lwb-Au68TKUqflPorY2Fmcuw5vIoUs5gQyCLuxxxxxxxxxxxxxx
```

Edit the section `hatchery.swarm` in the [CDS Configuration]({{< relref "/hosting/configuration.md">}}) file.
The token have to be set on the key `hatchery.swarm.commonConfiguration.api.http.token`.

This hatchery use the standard Docker environment variables to connect to a Docker host.

Then start hatchery:

```bash
export DOCKER_HOST=tcp://xx.xx.xx.xx:2375
engine start hatchery:swarm --config config.toml
```

This hatchery will now start worker of model 'docker' on you Docker installation.

## Docker engine maintenance

The hatchery keeps working when one of its Docker engines does not answer, or not in time, for instance an overloaded host: that engine is paused, while the other engines keep being provisioned and cleaned up. The hatchery starts no container on a paused engine for one minute, then twice as long each time it still does not answer, up to ten minutes; a container that starts on the engine again resets this duration. When all its engines are paused, the hatchery takes no job, and jobs wait in the queue instead of failing one spawn attempt after another. A job whose worker could not be started because the engine did not answer, or because no engine had room for it (full, paused or drained engines), goes back to the queue without counting towards the scheduling errors that fail it (`api.workflowv2.jobSchedulingMaxErrors`), nor towards the attempts of the hatchery (`provision.maxAttemptsNumberBeforeFailure`). It waits there up to `api.workflowv2.jobWaitingTimeout`.

A job is only taken when an engine has room for its worker and all its services. A job needing more containers than the `maxContainers` of every engine can never start, so it fails with that reason instead of waiting.

Job infos only tell what failed (for instance `unable to start container <worker>` or `the docker engine did not answer`); the Docker error itself is in the hatchery logs.

To take an engine out of service without interrupting running jobs, drain it with the `cds.hatchery.drain=true` engine label, for instance in `/etc/docker/daemon.json`:

```json
{
  "labels": ["cds.hatchery.drain=true"]
}
```

Then reload the Docker daemon (`systemctl reload docker`); no restart is needed. Within a few seconds the hatchery stops starting containers on that engine, but keeps managing the existing ones: running jobs end normally, and their containers and services are removed as usual. The engine is empty once no container with the `hatchery` label remains on it. Remove the label and reload the daemon again to put the engine back in service.

The hatchery status reports the number of drained engines (`DockerEngines.Drained`) and of paused ones (`DockerEngines.Paused`).

## Setup a worker model

See [Tutorial]({{< relref "/docs/tutorials/worker_model-docker/_index.md" >}})
