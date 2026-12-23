// Package version holds the version both programs report.
package version

import "regexp"

// Version is set at build time.
var Version = "dev"

var release = regexp.MustCompile(`^v\d+\.\d+\.\d+(-(alpha|beta|rc)\.\d+)?$`)

// InstallerURL is where this release's installer is published. It is empty for other builds.
func InstallerURL() string {
	if !release.MatchString(Version) {
		return ""
	}
	return "https://github.com/devsnurul/simple_panel/releases/download/" + Version + "/install.sh"
}
