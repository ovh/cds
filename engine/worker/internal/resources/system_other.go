//go:build !linux

package resources

func systemProbe() *probe {
	return nil
}
