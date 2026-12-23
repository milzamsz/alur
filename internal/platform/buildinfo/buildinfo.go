// Package buildinfo says which build is running. The release pipeline sets Version and Commit with
// -ldflags; a plain go build falls back to what the Go toolchain recorded.
package buildinfo

import (
	"runtime"
	"runtime/debug"
)

// Set at link time: -ldflags "-X alur.work/v2/internal/platform/buildinfo.Version=2.0.0 -X ...Commit=abc123".
var (
	Version = ""
	Commit  = ""
)

// Info is what /version and the build_info metric report.
type Info struct {
	Version string `json:"version"`
	Commit  string `json:"commit"`
	Go      string `json:"go"`
}

// Get returns the running build. Without a release version the version is "dev"; without a link-time commit the
// commit is the one the go command stamped from git. A part that is still unknown is "unknown", never empty, so
// a scrape always has a value.
func Get() Info {
	i := Info{Version: Version, Commit: Commit, Go: runtime.Version()}
	if bi, ok := debug.ReadBuildInfo(); ok {
		if i.Commit == "" {
			for _, s := range bi.Settings {
				if s.Key == "vcs.revision" {
					i.Commit = s.Value
					break
				}
			}
		}
		if i.Version == "" && bi.Main.Version != "" && bi.Main.Version != "(devel)" {
			i.Version = bi.Main.Version
		}
	}
	if i.Version == "" {
		i.Version = "dev"
	}
	if i.Commit == "" {
		i.Commit = "unknown"
	}
	return i
}
