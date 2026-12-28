package main

import (
	"strconv"
	"strings"
)

// go-dump stops at nil contexts. Bind the worker settings individually
// because binding an empty parent can hide its children in Viper.
func workerSecurityContextEnv(envs map[string]string) {
	const pod = "CDS_HATCHERY_KUBERNETES_WORKERPODSECURITYCONTEXT"
	const container = "CDS_HATCHERY_KUBERNETES_WORKERCONTAINERSECURITYCONTEXT"
	const drop = container + "_CAPABILITIES_DROP"
	delete(envs, pod)
	delete(envs, container)
	for _, key := range []string{
		pod + "_RUNASUSER",
		pod + "_FSGROUP",
		pod + "_RUNASNONROOT",
		pod + "_SECCOMPPROFILE_TYPE",
		container + "_ALLOWPRIVILEGEESCALATION",
	} {
		envs[key] = strings.Trim(envs[key], `"`)
	}

	// go-dump indexes slices, while Viper expects one comma-separated value.
	var capabilities []string
	for i := 0; ; i++ {
		key := drop + "_DROP" + strconv.Itoa(i)
		value, ok := envs[key]
		if !ok {
			break
		}
		capabilities = append(capabilities, strings.Trim(value, `"`))
		delete(envs, key)
	}
	envs[drop] = strings.Join(capabilities, ",")
}
