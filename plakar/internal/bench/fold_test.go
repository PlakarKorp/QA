// Copyright (c) 2026 PlakarKorp
// ISC License (see LICENSE)

package bench_test

import (
	"strings"
	"testing"

	"github.com/PlakarKorp/QA/plakar/internal/bench"
)

func TestFold(t *testing.T) {
	tests := []struct {
		name, in, want string
		total          int
	}{
		{
			name:  "user and kernel, root first",
			in:    "warm 1 plakar \n        runtime.goexit.abi0+1\n\n@[\n        vfs_read+10\n        do_syscall_64+0x5f\n, \n        main.read+4\n        main.main+8\n, plakar]: 3\n",
			want:  "plakar;main.main;main.read;do_syscall_64_[k];vfs_read_[k] 3\n",
			total: 3,
		},
		{
			name:  "same functions at different offsets merge",
			in:    "@[\n, \n        main.f+1\n, plakar]: 1\n@[\n, \n        main.f+2\n, plakar]: 2\n",
			want:  "plakar;main.f 3\n",
			total: 3,
		},
		{
			name:  "kernel thread",
			in:    "@[\n        kthread+1\n, \n, kworker/0:1]: 1\n",
			want:  "kworker/0:1;kthread_[k] 1\n",
			total: 1,
		},
		{
			name:  "commas and separators inside a symbol",
			in:    "@[\n, \n        main.g[go.shape.int,go.shape.struct { a int; b int }]+7\n, s3Storage]: 1\n",
			want:  "s3Storage;main.g[go.shape.int,go.shape.struct { a int: b int }] 1\n",
			total: 1,
		},
		{name: "no samples"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out strings.Builder
			total, err := bench.Fold(strings.NewReader(tt.in), &out)
			if err != nil {
				t.Fatal(err)
			}
			if out.String() != tt.want || total != tt.total {
				t.Errorf("got %q (%d), want %q (%d)", out.String(), total, tt.want, tt.total)
			}
		})
	}
}
