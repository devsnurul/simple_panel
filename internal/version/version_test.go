package version

import "testing"

func TestInstallerURLOnlyForReleases(t *testing.T) {
	defer func(v string) { Version = v }(Version)
	for v, want := range map[string]bool{"v1.2.3": true, "v0.1.0-alpha.2": true, "dev": false,
		"v0.1.0-alpha.1-5-g1a2b3c4": false, "v1.2.3-dirty": false, "2ad8ab2": false} {
		Version = v
		if got := InstallerURL() != ""; got != want {
			t.Errorf("%s: got an address: %v, want %v", v, got, want)
		}
	}
}
