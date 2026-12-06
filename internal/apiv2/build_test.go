package apiv2

import (
	"runtime/debug"
	"testing"
)

func TestBuildVersion(t *testing.T) {
	const rev = "0123456789abcdef0123456789abcdef01234567"
	vcs := func(revision, modified string) []debug.BuildSetting {
		return []debug.BuildSetting{{Key: "vcs.revision", Value: revision}, {Key: "vcs.modified", Value: modified}}
	}
	cases := []struct {
		name string
		info debug.BuildInfo
		want string
	}{
		{"clean commit", debug.BuildInfo{Settings: vcs(rev, "false")}, "0123456789ab"},
		{"modified tree", debug.BuildInfo{Settings: vcs(rev, "true")}, "0123456789ab-dirty"},
		{"short revision", debug.BuildInfo{Settings: vcs("abc", "false")}, "abc"},
		{"commit over module version", debug.BuildInfo{Main: debug.Module{Version: "v1.2.3"}, Settings: vcs(rev, "false")},
			"0123456789ab"},
		{"module version", debug.BuildInfo{Main: debug.Module{Version: "v1.2.3"}}, "v1.2.3"},
		{"devel", debug.BuildInfo{Main: debug.Module{Version: "(devel)"}}, "unknown"},
		{"nothing", debug.BuildInfo{}, "unknown"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := buildVersion(&tc.info); got != tc.want {
				t.Fatalf("buildVersion = %q, want %q", got, tc.want)
			}
		})
	}
}
