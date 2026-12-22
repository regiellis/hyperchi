package main

import (
	"bytes"
	"runtime/debug"
	"strings"
	"testing"
)

func TestDescribeBuild(t *testing.T) {
	framework := &debug.Module{Path: frameworkModule, Version: "v0.8.0"}
	local := &debug.Module{Path: frameworkModule, Version: "v0.8.0", Replace: &debug.Module{Path: "../.."}}
	for _, tt := range []struct {
		name, version string
		deps          []*debug.Module
		want          string
	}{
		{"released", "v0.8.1", []*debug.Module{{Path: "github.com/spf13/cobra", Version: "v1.10.2"}, framework}, "v0.8.1 (framework v0.8.0, go1.27.5)"},
		{"checkout", "", []*debug.Module{local}, "(devel) (framework v0.8.0 from a local checkout, go1.27.5)"},
		{"no framework recorded", "v0.8.1", nil, "v0.8.1 (go1.27.5)"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			info := &debug.BuildInfo{GoVersion: "go1.27.5", Main: debug.Module{Version: tt.version}, Deps: tt.deps}
			if got := describeBuild(info); got != tt.want {
				t.Errorf("describeBuild() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestVersionFlag(t *testing.T) {
	for _, flag := range []string{"--version", "-v"} {
		var out bytes.Buffer
		cmd := newRootCmd()
		cmd.SetOut(&out)
		cmd.SetArgs([]string{flag})
		if err := cmd.Execute(); err != nil {
			t.Fatalf("%s: %v", flag, err)
		}
		if !strings.HasPrefix(out.String(), "hyperchi version ") {
			t.Errorf("%s printed %q", flag, out.String())
		}
	}
}
