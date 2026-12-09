package sdk

import (
	"fmt"
	"testing"

	"github.com/rockbears/yaml"
	"github.com/stretchr/testify/require"
)

func TestWorkerDockerModelWithoutImage(t *testing.T) {
	dockerWM := `
    name: debian9
    description: "my debian worker model"
    type: docker
    spec:
      envs:
        CDS_GRAYLOG_EXTRA_KEY: '{{.GraylogExtraKey}}'
        CDS_GRAYLOG_EXTRA_VALUE: '{{.GraylogExtraValue}}'
        CDS_GRAYLOG_HOST: '{{.GraylogHost}}'
        CDS_GRAYLOG_PORT: '{{.GraylogPort}}'
  `

	var dockerModel V2WorkerModel
	require.NoError(t, yaml.Unmarshal([]byte(dockerWM), &dockerModel))

	err := dockerModel.LintYamlDefinition()
	require.NotEqual(t, 0, len(err))
	require.Contains(t, fmt.Sprintf("%v", err), "image is required")
}

func TestWorkerDockerModelWrongType(t *testing.T) {
	dockerWM := `
    name: debian9
    description: "my debian worker model"
    type: marathon
    spec:
      envs:
        CDS_GRAYLOG_EXTRA_KEY: '{{.GraylogExtraKey}}'
        CDS_GRAYLOG_EXTRA_VALUE: '{{.GraylogExtraValue}}'
        CDS_GRAYLOG_HOST: '{{.GraylogHost}}'
        CDS_GRAYLOG_PORT: '{{.GraylogPort}}'
  `

	var dockerModel V2WorkerModel
	require.NoError(t, yaml.Unmarshal([]byte(dockerWM), &dockerModel))

	err := dockerModel.LintYamlDefinition()
	require.NotEqual(t, 0, len(err))
	require.Contains(t, fmt.Sprintf("%v", err), "type must be one of the following")
}

func TestWorkerDockerModelOK(t *testing.T) {
	dockerWM := `
    name: debian9
    description: "my debian worker model"
    osarch: linux/amd64
    type: docker
    spec:
      image: myimage
  `

	var dockerModel V2WorkerModel
	require.NoError(t, yaml.Unmarshal([]byte(dockerWM), &dockerModel))

	require.Nil(t, dockerModel.LintYamlDefinition())
}

func lintVMModel(t *testing.T, osarch, spec string) []error {
	wm := `
    name: my-vm
    osarch: ` + osarch + `
    type: vm
    spec:
` + spec
	var model V2WorkerModel
	require.NoError(t, yaml.Unmarshal([]byte(wm), &model))
	return model.LintYamlDefinition()
}

// The vm type is generic: the OS of the VM is the osarch of the model, so the
// same type serves macOS and Linux hosts, and the flavor is optional
func TestWorkerVMModelOK(t *testing.T) {
	require.Nil(t, lintVMModel(t, "darwin/arm64", `
      image: ghcr.io/cirruslabs/macos-tahoe-xcode:latest
`))
	require.Nil(t, lintVMModel(t, "darwin/arm64", `
      image: ghcr.io/cirruslabs/macos-tahoe-xcode:latest
      flavor: macos-l
`))
	require.Nil(t, lintVMModel(t, "linux/amd64", `
      image: debian-13
`))
}

// The hatchery cannot boot a VM without its image
func TestWorkerVMModelWithoutImage(t *testing.T) {
	errs := lintVMModel(t, "darwin/arm64", `
      flavor: macos-l
`)
	require.NotEmpty(t, errs)
	require.Contains(t, fmt.Sprintf("%v", errs), "image is required")
}

// A job picks its size with runs-on.flavor: it wins over the default flavor of
// the vm model, which wins over the hatchery default
func TestWorkerVMModelFlavor(t *testing.T) {
	model := WorkerStarterWorkerModel{
		ModelV2: &V2WorkerModel{Type: WorkerModelTypeVM},
		VMSpec:  V2WorkerModelVMSpec{Image: "img", Flavor: "macos-m"},
	}
	require.Equal(t, "macos-m", model.GetFlavor(nil, "default"))

	model.Flavor = "macos-l"
	require.Equal(t, "macos-l", model.GetFlavor(nil, "default"))

	model = WorkerStarterWorkerModel{ModelV2: &V2WorkerModel{Type: WorkerModelTypeVM}, VMSpec: V2WorkerModelVMSpec{Image: "img"}}
	require.Equal(t, "default", model.GetFlavor(nil, "default"))
}
