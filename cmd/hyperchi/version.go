package main

import (
	"fmt"
	"runtime/debug"
)

const frameworkModule = "github.com/regiellis/hyperchi"

// cliVersion reports what `hyperchi --version` prints. The go command records
// the module version in the binary, so a release needs no constant to bump.
func cliVersion() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "unknown"
	}
	return describeBuild(info)
}

func describeBuild(info *debug.BuildInfo) string {
	version := info.Main.Version
	if version == "" {
		version = "(devel)"
	}
	for _, dep := range info.Deps {
		if dep.Path != frameworkModule {
			continue
		}
		framework := dep.Version
		if dep.Replace != nil {
			framework += " from a local checkout"
		}
		return fmt.Sprintf("%s (framework %s, %s)", version, framework, info.GoVersion)
	}
	return fmt.Sprintf("%s (%s)", version, info.GoVersion)
}
