package swarm

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	types "github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/container"
	"github.com/rockbears/log"

	"github.com/ovh/cds/sdk"
	"github.com/ovh/cds/sdk/hatchery"
	cdslog "github.com/ovh/cds/sdk/log"
)

const (
	bridge  = "bridge"
	docker0 = "docker0"
)

func (h *HatcherySwarm) killAndRemove(ctx context.Context, dockerClient *dockerClient, ID string, containers Containers) error {
	ctxList, cancelList := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancelList()
	ct, err := dockerClient.ContainerInspect(ctxList, ID)
	if err == nil && ct.ContainerJSONBase != nil && ct.Config != nil {
		h.sendContainerEndReason(ctx, ct.Config.Labels, ct.State)
	}
	if err != nil {
		//If there is an error, we try to remove the container
		if strings.Contains(err.Error(), "No such container") {
			log.Debug(ctx, "hatchery> swarm> killAndRemove> cannot InspectContainer: %v on %s", err, dockerClient.name)
			return nil
		}
		log.Info(ctx, "hatchery> swarm> killAndRemove> cannot InspectContainer: %v on %s", err, dockerClient.name)
	} else if strings.HasPrefix(ct.Name, "/register-") {
		// If its a worker "register", check registration before deleting it
		modelPath := ct.Config.Labels[LabelWorkerModelPath]

		if err := hatchery.CheckWorkerModelRegister(ctx, h, modelPath); err != nil {
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute*2)
			defer cancel()
			logsOpts := container.LogsOptions{
				Details:    true,
				ShowStderr: true,
				ShowStdout: true,
				Timestamps: true,
				Since:      "10s",
			}
			var spawnErr = sdk.SpawnErrorForm{
				Error: sdk.NewErrorFrom(err, "an error occurred when registering the model with container name: %s", ct.Name).Error(),
			}

			logsReader, errL := dockerClient.ContainerLogs(ctx, ct.ID, logsOpts)
			if errL != nil {
				log.Error(ctx, "hatchery> swarm> killAndRemove> cannot get logs from docker for containers service %s %v : %v", ct.ID, ct.Name, errL)
				spawnErr.Logs = []byte(fmt.Sprintf("unable to get container logs: %v", errL))
			} else if logsReader != nil {
				defer logsReader.Close()
				logs, errR := io.ReadAll(logsReader)
				if errR != nil {
					spawnErr.Logs = []byte(fmt.Sprintf("unable to get read container logs: %v", errR))
				} else if logs != nil {
					spawnErr.Logs = logs
				}
			}

			tuple := strings.SplitN(modelPath, "/", 2)
			if err := h.CDSClient().WorkerModelSpawnError(tuple[0], tuple[1], spawnErr); err != nil {
				log.Error(ctx, "hatchery> swarm> killAndRemove> error on call client.WorkerModelSpawnError on worker model %s for register: %s", modelPath, err)
			}
		}
	} else if _, ok := ct.Config.Labels[LabelJobID]; ok && sdk.IsValidUUID(ct.Config.Labels[LabelJobID]) {

		if ct.State.ExitCode != 0 {
			log.Debug(ctx, "getting logs from worker model v2 - container exit code: %+v", ct.State)

			logsOpts := container.LogsOptions{
				Details:    true,
				ShowStderr: true,
				ShowStdout: true,
				Timestamps: true,
				Since:      "10s",
			}
			logsReader, errL := dockerClient.ContainerLogs(ctx, ct.ID, logsOpts)

			errmsg := fmt.Sprintf("an error occurred when running the model with container name: %s", ct.Name)

			var logs string
			if errL != nil {
				log.Error(ctx, "hatchery> swarm> killAndRemove> cannot get logs from docker for containers service %s %v : %v", ct.ID, ct.Name, errL)
				logs = fmt.Sprintf("unable to get container logs: %v", errL)
			} else if logsReader != nil {
				defer logsReader.Close()
				l, errR := io.ReadAll(logsReader)
				if errR != nil {
					logs = fmt.Sprintf("unable to get read container logs: %v", errR)
				} else {
					logs = string(l)
				}
			}

			msg := fmt.Sprintf("Hatchery %v - error on exit container: %s logs: %v", h.Name(), errmsg, strings.ReplaceAll(logs, "\u0000", ""))
			log.Error(ctx, "job info err: %v", msg)
			if strings.Contains(msg, "curl: not found") {
				if err := h.CDSClientV2().V2QueueJobResult(ctx, h.GetRegion(), ct.Config.Labels[LabelJobID], sdk.V2WorkflowRunJobResult{
					Status: sdk.V2WorkflowRunJobStatusFail,
					Error:  "worker model must have curl binary",
				}); err != nil {
					return err
				}
			}
		}
	}

	if err := h.killAndRemoveContainer(ctx, dockerClient, ID); err != nil {
		return sdk.WrapError(err, "%s on %s", sdk.StringFirstN(ID, 7), dockerClient.name)
	}

	//If there is no network settings, stop here
	if ct.NetworkSettings == nil {
		return nil
	}

	for _, cnetwork := range ct.NetworkSettings.Networks {
		//Get the network
		ctxList, cancelList := context.WithTimeout(context.Background(), 3*time.Second)
		network, err := dockerClient.NetworkInspect(ctxList, cnetwork.NetworkID, types.NetworkInspectOptions{})
		if err != nil {
			cancelList()
			if !strings.Contains(err.Error(), "No such network") {
				return sdk.WrapError(err, "unable to get network for %s on %s", sdk.StringFirstN(ID, 7), dockerClient.name)
			}
			continue
		}

		//If it's the default docker bridge... skip
		if network.Driver != bridge || network.Name == docker0 || network.Name == bridge {
			cancelList()
			continue
		}

		// If we succeed to get the network, kill and remove all the container on the network
		if netname, ok := network.Labels["worker_net"]; ok {
			log.Debug(ctx, "hatchery> swarm> killAndRemove> Remove network %s", netname)
			for id := range network.Containers {

				c := containers.GetByID(id)
				if c != nil {
					h.sendServiceEndReason(ctx, dockerClient, *c)
					// Send final logs before deleting service container
					jobIdentifiers := hatchery.GetServiceIdentifiersFromLabels(c.Labels)
					if jobIdentifiers == nil {
						log.Error(ctx, "killAwolWorker> unable to get identifiers from containers labels")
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
				}

				if err := h.killAndRemoveContainer(ctx, dockerClient, id); err != nil {
					log.Error(ctx, "hatchery> swarm> killAndRemove> unable to kill and remove container %s on %s err:%s", sdk.StringFirstN(id, 12), dockerClient.name, err)
				}
			}
		}
		cancelList()

		//Finally remove the network
		log.Info(ctx, "hatchery> swarm> remove network %s (%s)", network.Name, network.ID)
		ctxDocker, cancelRemove := context.WithTimeout(context.Background(), 10*time.Second)
		if err := dockerClient.NetworkRemove(ctxDocker, network.ID); err != nil {
			log.Error(ctx, "hatchery> swarm> killAndRemove> unable to kill and remove network %s from %s err:%s", sdk.StringFirstN(network.ID, 12), dockerClient.name, err)
		}
		cancelRemove()
	}
	return nil
}

func (h *HatcherySwarm) killAndRemoveContainer(ctx context.Context, dockerClient *dockerClient, ID string) error {
	log.Debug(ctx, "hatchery> swarm> killAndRemove> remove container %s on %s", ID, dockerClient.name)
	ctxDocker, cancelList := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancelList()
	if err := dockerClient.ContainerKill(ctxDocker, ID, "SIGKILL"); err != nil {
		if !strings.Contains(err.Error(), "is not running") && !strings.Contains(err.Error(), "No such container") {
			return sdk.WrapError(err, "err on kill container %v from %s", err, dockerClient.name)
		}
	}

	ctxDockerRemove, cancelList := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancelList()
	if err := dockerClient.ContainerRemove(ctxDockerRemove, ID, container.RemoveOptions{RemoveVolumes: true, Force: true}); err != nil {
		// container could be already removed by a previous call to docker
		if !strings.Contains(err.Error(), "No such container") && !strings.Contains(err.Error(), "is already in progress") {
			log.Error(ctx, "Unable to remove container %s from %s: %v", ID, dockerClient.name, err)
		}
	}

	return nil
}

func (h *HatcherySwarm) killAwolNetworks(ctx context.Context) error {
	for _, dockerClient := range h.dockerClients {
		//Checking networks
		ctxDocker, cancelList := context.WithTimeout(context.Background(), 5*time.Second)
		nets, errLN := dockerClient.NetworkList(ctxDocker, types.NetworkListOptions{})
		if errLN != nil {
			log.Warn(ctx, "hatchery> swarm> killAwolNetworks> Cannot get networks on %s: %s", dockerClient.name, errLN)
			cancelList()
			continue
		}

		for i := range nets {
			ctxDocker, cancelNet := context.WithTimeout(context.Background(), 5*time.Second)
			n, err := dockerClient.NetworkInspect(ctxDocker, nets[i].ID, types.NetworkInspectOptions{})
			if err != nil {
				log.Warn(ctx, "hatchery> swarm> killAwolNetworks> Unable to get network info: %v", err)
				cancelNet()
				continue
			}
			cancelNet()
			if n.Driver != bridge || n.Name == docker0 || n.Name == bridge {
				continue
			}

			if _, ok := n.Labels["worker_net"]; !ok {
				continue
			}

			if len(n.Containers) > 0 {
				continue
			}

			// if network created less than 10 min, keep it alive for now
			if time.Since(n.Created) < 10*time.Minute {
				continue
			}
			log.Info(ctx, "hatchery> swarm> killAwolNetworks> remove network[%s] %s on %s (created on %v)", n.ID, n.Name, dockerClient.name, n.Created)
			ctxDocker2, cancelRemove := context.WithTimeout(context.Background(), 5*time.Second)
			if err := dockerClient.NetworkRemove(ctxDocker2, n.ID); err != nil {
				log.Warn(ctx, "hatchery> swarm> killAwolNetworks> Unable to delete network %s err:%s", n.Name, err)
			}
			cancelRemove()
		}
		cancelList()
	}
	return nil
}
