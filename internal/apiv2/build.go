package apiv2

import "runtime/debug"

// Build version parts.
const (
	unknownBuild = "unknown"
	develVersion = "(devel)"
	dirtySuffix  = "-dirty"
	// shortRevision is how many hex digits of the commit a build names.
	shortRevision = 12
)

// BuildVersion names the running binary: its commit, with -dirty for a
// modified tree, else its module version, else "unknown".
func BuildVersion() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return unknownBuild
	}
	return buildVersion(info)
}

func buildVersion(info *debug.BuildInfo) string {
	var revision, modified string
	for _, s := range info.Settings {
		switch s.Key {
		case "vcs.revision":
			revision = s.Value
		case "vcs.modified":
			modified = s.Value
		}
	}
	if revision != "" {
		if len(revision) > shortRevision {
			revision = revision[:shortRevision]
		}
		if modified == "true" {
			revision += dirtySuffix
		}
		return revision
	}
	if v := info.Main.Version; v != "" && v != develVersion {
		return v
	}
	return unknownBuild
}
