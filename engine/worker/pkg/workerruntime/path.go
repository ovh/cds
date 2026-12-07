package workerruntime

import (
	"runtime"
	"strings"

	"github.com/ovh/cds/sdk"
)

// pathEnv is how an OS lists paths in its PATH variable and compares variable names: Windows
// usually names it Path, and compares names without case.
type pathEnv struct {
	separator string
	sameName  func(a, b string) bool
}

var (
	unixPathEnv    = pathEnv{separator: ":", sameName: func(a, b string) bool { return a == b }}
	windowsPathEnv = pathEnv{separator: ";", sameName: strings.EqualFold}
)

// MergePath returns env with its PATH variable made of before, the current entries, then after,
// without duplicates. The variable is added when env has none.
func MergePath(env []string, before, after []string) []string {
	p := unixPathEnv
	if runtime.GOOS == "windows" {
		p = windowsPathEnv
	}
	return p.merge(env, before, after)
}

func (p pathEnv) merge(env []string, before, after []string) []string {
	key := "PATH"
	index := -1
	for i, e := range env {
		if k, _, _ := strings.Cut(e, "="); p.sameName(k, key) {
			key, index = k, i
			break
		}
	}

	var current []string
	if index >= 0 {
		_, v, _ := strings.Cut(env[index], "=")
		current = strings.Split(v, p.separator)
	}

	var entries []string
	for _, list := range [][]string{before, current, after} {
		for _, e := range list {
			if e != "" {
				entries = append(entries, e)
			}
		}
	}
	value := key + "=" + strings.Join(sdk.Unique(entries), p.separator)

	res := append([]string(nil), env...)
	if index >= 0 {
		res[index] = value
	} else {
		res = append(res, value)
	}
	return res
}
