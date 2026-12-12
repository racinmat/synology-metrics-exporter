package quota

import (
	"errors"
	"testing"
)

const header = "qgroupid         rfer         excl     max_rfer     max_excl \n" +
	"--------         ----         ----     --------     -------- \n"

func TestParseQgroupShow(t *testing.T) {
	tests := []struct {
		name   string
		stdout string
		stderr string
		want   Usage
		err    error
	}{
		{
			name:   "limited",
			stdout: header + "0/1234   68618530816  68618530816 107374182400         none \n",
			want:   Usage{UsedBytes: 68618530816, LimitBytes: 107374182400, Limited: true},
		},
		{
			name:   "unlimited",
			stdout: header + "0/257 16384 16384 none none\n",
			want:   Usage{UsedBytes: 16384},
		},
		{
			name:   "zero limit is a limit",
			stdout: header + "0/257 0 0 0 none\n",
			want:   Usage{Limited: true},
		},
		{name: "diagnostics on stderr", stdout: header + "0/257 1 1 none none\n", stderr: "WARNING: qgroup data inconsistent\n", err: ErrDiagnostics},
		{name: "ancestor qgroup", stdout: header + "0/257 1 1 none none\n1/100 1 1 none none\n", err: ErrUnsupportedQgroups},
		{name: "no rows", stdout: header, err: ErrUnsupportedQgroups},
		{name: "not level 0", stdout: header + "1/257 1 1 none none\n", err: ErrUnsupportedQgroups},
		{name: "exclusive limit", stdout: header + "0/257 1 1 none 4096\n", err: ErrExclusiveLimit},
		{name: "human readable size", stdout: header + "0/257 1.00GiB 1 none none\n", err: ErrUnexpectedFormat},
		{name: "negative size", stdout: header + "0/257 -1 1 none none\n", err: ErrUnexpectedFormat},
		{name: "missing column", stdout: "qgroupid rfer excl max_rfer\n-------- ---- ---- --------\n0/257 1 1 none\n", err: ErrUnexpectedFormat},
		{name: "missing separator", stdout: "qgroupid rfer excl max_rfer max_excl\n0/257 1 1 none none\n", err: ErrUnexpectedFormat},
		{name: "short row", stdout: header + "0/257 1 1 none\n", err: ErrUnexpectedFormat},
		{name: "empty output", err: ErrUnexpectedFormat},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParseQgroupShow([]byte(tt.stdout), []byte(tt.stderr))
			if !errors.Is(err, tt.err) {
				t.Fatalf("error = %v, want %v", err, tt.err)
			}
			if got != tt.want {
				t.Fatalf("usage = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestParseQgroupShowColumnOrder(t *testing.T) {
	stdout := "max_rfer rfer qgroupid max_excl excl\n-------- ---- -------- -------- ----\n2048 1024 0/300 none 1024\n"
	got, err := ParseQgroupShow([]byte(stdout), nil)
	if err != nil {
		t.Fatal(err)
	}
	if want := (Usage{UsedBytes: 1024, LimitBytes: 2048, Limited: true}); got != want {
		t.Fatalf("usage = %+v, want %+v", got, want)
	}
}
