package main

import (
	"fmt"
	"runtime/debug"

	"golang.org/x/mod/module"
)

var (
	// Version, Commit, and Date are populated by the release workflow via ldflags.
	Version = "dev"
	Commit  = "none"
	Date    = "unknown"
)

func installedVersion() string {
	info, _ := debug.ReadBuildInfo()
	return resolveVersion(Version, info)
}

func resolveVersion(releaseVersion string, info *debug.BuildInfo) string {
	if releaseVersion != "" && releaseVersion != "dev" {
		return releaseVersion
	}
	if info == nil || info.Main.Version == "" || info.Main.Version == "(devel)" {
		return "dev"
	}
	for _, setting := range info.Settings {
		// Recent Go versions derive a pseudoversion for a local checkout.
		// Keep that build local while retaining versioned go install builds.
		if setting.Key == "vcs.revision" && module.IsPseudoVersion(info.Main.Version) {
			return "dev"
		}
		if setting.Key == "vcs.modified" && setting.Value == "true" {
			return "dev"
		}
	}
	return info.Main.Version
}

func printVersion() {
	fmt.Printf("agent-init %s\n", installedVersion())
	if Commit != "none" {
		fmt.Printf("Commit: %s\n", Commit)
	}
	if Date != "unknown" {
		fmt.Printf("Build date: %s\n", Date)
	}
}
