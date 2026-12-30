package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/spf13/viper"
	"github.com/stretchr/testify/require"
	v1 "k8s.io/api/core/v1"
)

func TestKubernetesWorkerSecurityContextEnv(t *testing.T) {
	const pod = "CDS_HATCHERY_KUBERNETES_WORKERPODSECURITYCONTEXT_"
	const container = "CDS_HATCHERY_KUBERNETES_WORKERCONTAINERSECURITYCONTEXT_"
	args := []string{"hatchery:kubernetes"}
	load := func(file string) Configuration {
		viper.Reset()
		return configImport(args, file, "", "", "", "", true)
	}
	t.Cleanup(viper.Reset)
	file := filepath.Join(t.TempDir(), "cds.toml")
	require.NoError(t, os.WriteFile(file, []byte(`
[hatchery.kubernetes]
namespace = "test"
[hatchery.kubernetes.workerPodSecurityContext]
runAsUser = 10001
fsGroup = 2000
[hatchery.kubernetes.workerContainerSecurityContext]
allowPrivilegeEscalation = true
`), 0600))

	t.Setenv("CDS_HATCHERY_KUBERNETES_NAMESPACE", "test")
	for _, key := range []string{pod + "RUNASUSER", pod + "FSGROUP", pod + "RUNASNONROOT", pod + "SECCOMPPROFILE_TYPE", container + "ALLOWPRIVILEGEESCALATION", container + "CAPABILITIES_DROP"} {
		t.Setenv(key, "")
	}
	defaults := load("").Hatchery.Kubernetes
	require.Nil(t, defaults.WorkerPodSecurityContext)
	require.Nil(t, defaults.WorkerContainerSecurityContext)

	t.Setenv(pod+"RUNASUSER", "12345")
	t.Setenv(pod+"RUNASNONROOT", "true")
	t.Setenv(pod+"SECCOMPPROFILE_TYPE", "RuntimeDefault")
	t.Setenv(container+"ALLOWPRIVILEGEESCALATION", "false")
	t.Setenv(container+"CAPABILITIES_DROP", "ALL")
	for _, path := range []string{"", file} {
		conf := load(path)
		require.NotNil(t, conf.Hatchery)
		k := conf.Hatchery.Kubernetes
		require.NotNil(t, k)
		require.NotNil(t, k.WorkerPodSecurityContext)
		require.Equal(t, new(int64(12345)), k.WorkerPodSecurityContext.RunAsUser)
		require.Equal(t, new(true), k.WorkerPodSecurityContext.RunAsNonRoot)
		require.Equal(t, &v1.SeccompProfile{Type: v1.SeccompProfileTypeRuntimeDefault}, k.WorkerPodSecurityContext.SeccompProfile)
		if path != "" {
			require.Equal(t, new(int64(2000)), k.WorkerPodSecurityContext.FSGroup)
		}
		require.Equal(t, &v1.SecurityContext{
			AllowPrivilegeEscalation: new(false),
			Capabilities:             &v1.Capabilities{Drop: []v1.Capability{"ALL"}},
		}, k.WorkerContainerSecurityContext)
		env := configToEnvVariables(conf)
		require.NotContains(t, env, container+"CAPABILITIES_DROP_DROP0")
		require.Equal(t, "ALL", env[container+"CAPABILITIES_DROP"])
		require.Equal(t, "RuntimeDefault", env[pod+"SECCOMPPROFILE_TYPE"])
	}

	t.Setenv(container+"CAPABILITIES_DROP", "CHOWN,KILL")
	conf := load("")
	require.Equal(t, []v1.Capability{"CHOWN", "KILL"}, conf.Hatchery.Kubernetes.WorkerContainerSecurityContext.Capabilities.Drop)
	require.Equal(t, "CHOWN,KILL", configToEnvVariables(conf)[container+"CAPABILITIES_DROP"])
}

func TestKubernetesWorkerSecurityContextFSGroupRoundTrip(t *testing.T) {
	const key = "CDS_HATCHERY_KUBERNETES_WORKERPODSECURITYCONTEXT_FSGROUP"
	args := []string{"hatchery:kubernetes"}
	viper.Reset()
	t.Cleanup(viper.Reset)
	t.Setenv(key, "")
	t.Setenv("CDS_HATCHERY_KUBERNETES_NAMESPACE", "test")
	file := filepath.Join(t.TempDir(), "cds.toml")
	require.NoError(t, os.WriteFile(file, []byte(`
[hatchery.kubernetes.workerPodSecurityContext]
fsGroup = 2000
`), 0600))
	conf := configImport(args, file, "", "", "", "", true)
	exported := configToEnvVariables(conf)
	require.Equal(t, "2000", exported[key])

	viper.Reset()
	t.Setenv(key, exported[key])
	restored := configImport(args, "", "", "", "", "", true)
	pod := restored.Hatchery.Kubernetes.WorkerPodSecurityContext
	require.NotNil(t, pod)
	require.Equal(t, new(int64(2000)), pod.FSGroup)
}
