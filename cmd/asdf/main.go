// Main entrypoint for the CLI app
package main

import (
	"fmt"
	"runtime/debug"

	"github.com/asdf-vm/asdf/internal/cli"
	"golang.org/x/mod/module"
)

// Do not touch this next line
var version = "0.20.3" // x-release-please-version

// Placeholder for the real code
func main() {
	info, _ := debug.ReadBuildInfo()
	cli.Execute(buildFullVersion(version, info))
}

func buildFullVersion(version string, info *debug.BuildInfo) string {
	var revision, suffix string
	if info != nil {
		for _, setting := range info.Settings {
			switch setting.Key {
			case "vcs.revision":
				revision = setting.Value
			case "vcs.modified":
				if setting.Value == "true" {
					suffix = " (modified)"
				}
			}
		}
		if revision == "" {
			// Versioned go install builds may have a pseudo-version instead of VCS settings.
			revision, _ = module.PseudoVersionRev(info.Main.Version)
		}
	}
	if revision == "" {
		revision = "unknown"
	}

	return fmt.Sprintf("%s (revision %.7s)%s", version, revision, suffix)
}
