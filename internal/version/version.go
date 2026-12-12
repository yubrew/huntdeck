// Package version reports the build version of HuntDeck.
package version

import "runtime/debug"

// Version is set at build time with
// -ldflags "-X github.com/yubrew/huntdeck/internal/version.Version=v1.2.3".
var Version = "dev"

// String returns the version plus the VCS revision when the binary was built
// from a git checkout.
func String() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return Version
	}
	var rev string
	var dirty bool
	for _, s := range info.Settings {
		switch s.Key {
		case "vcs.revision":
			rev = s.Value
		case "vcs.modified":
			dirty = s.Value == "true"
		}
	}
	if rev == "" {
		return Version
	}
	if len(rev) > 12 {
		rev = rev[:12]
	}
	if dirty {
		rev += "-dirty"
	}
	return Version + " (" + rev + ")"
}
