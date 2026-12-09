package grpcplugin

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// A v2 worker points HOME_CDS_PLUGINS at its basedir, where the socket
// directory of the plugins (Library/Caches on macOS) does not exist. Starting a
// plugin must create it, or the plugin cannot listen and every step fails.
func TestStartPluginCreatesTheSocketDirectory(t *testing.T) {
	t.Setenv("HOME_CDS_PLUGINS", filepath.Join(t.TempDir(), "basedir"))
	t.Setenv("XDG_CACHE_HOME", "")
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)

	// A fake plugin: it announces its socket like a real one, then stays alive.
	_, socket, err := StartPlugin(ctx, "fake", t.TempDir(), "sh",
		[]string{"-c", `printf '%s' "$0"; sleep 10`, "fake.sock " + readyString}, os.Environ())

	require.NoError(t, err)
	require.Equal(t, "fake.sock", socket)
	require.DirExists(t, userCacheDir())
}
