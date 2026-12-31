package main

import "runtime/debug"

// version is set by release builds through -ldflags.
var version = ""

func buildVersion() string {
	if version != "" {
		return version
	}
	// go install records the module version instead.
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" {
		return info.Main.Version
	}
	return "dev"
}
