package workerruntime

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestMergePath(t *testing.T) {
	tests := []struct {
		name    string
		pathEnv pathEnv
		env     []string
		before  []string
		after   []string
		want    []string
	}{
		{
			name:    "unix",
			pathEnv: unixPathEnv,
			env:     []string{"HOME=/home/u", "PATH=/usr/bin:/bin", "PATHEXT=x"},
			after:   []string{"/opt/cds"},
			want:    []string{"HOME=/home/u", "PATH=/usr/bin:/bin:/opt/cds", "PATHEXT=x"},
		},
		{
			name:    "unix step paths before, duplicates removed",
			pathEnv: unixPathEnv,
			env:     []string{"PATH=/usr/bin:/bin"},
			before:  []string{"/tools", "/bin"},
			after:   []string{"/opt/cds", "/usr/bin"},
			want:    []string{"PATH=/tools:/bin:/usr/bin:/opt/cds"},
		},
		{
			name:    "unix name is case sensitive",
			pathEnv: unixPathEnv,
			env:     []string{"Path=/usr/bin"},
			after:   []string{"/opt/cds"},
			want:    []string{"Path=/usr/bin", "PATH=/opt/cds"},
		},
		{
			name:    "windows Path keeps its name",
			pathEnv: windowsPathEnv,
			env:     []string{`PATHEXT=.COM;.EXE`, `Path=C:\Windows\system32;C:\Windows`},
			before:  []string{`C:\tools`},
			after:   []string{`C:\cds`},
			want:    []string{`PATHEXT=.COM;.EXE`, `Path=C:\tools;C:\Windows\system32;C:\Windows;C:\cds`},
		},
		{
			name:    "missing variable is added",
			pathEnv: windowsPathEnv,
			env:     []string{"HOME=/home/u"},
			after:   []string{"/opt/cds"},
			want:    []string{"HOME=/home/u", "PATH=/opt/cds"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := append([]string(nil), tt.env...)
			require.Equal(t, tt.want, tt.pathEnv.merge(env, tt.before, tt.after))
			require.Equal(t, tt.env, env, "the given env must not be modified")
		})
	}
}
