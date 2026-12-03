//go:build linux

package resources

import "os"

func systemProbe() *probe {
	return newProbe("/", os.Getenv)
}
