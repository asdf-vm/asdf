package main

import (
	"runtime/debug"
	"testing"
)

func TestBuildFullVersion(t *testing.T) {
	for _, tc := range []struct {
		name string
		info *debug.BuildInfo
		want string
	}{
		{
			name: "clean VCS build",
			info: &debug.BuildInfo{Settings: []debug.BuildSetting{
				{Key: "vcs.revision", Value: "123456789abcdef"},
				{Key: "vcs.modified", Value: "false"},
			}},
			want: "0.20.3 (revision 1234567)",
		},
		{
			name: "modified VCS build",
			info: &debug.BuildInfo{
				Main: debug.Module{Version: "v0.20.4-0.20261226195420-9e107b37b08e"},
				Settings: []debug.BuildSetting{
					{Key: "vcs.modified", Value: "true"},
					{Key: "vcs.revision", Value: "123456789abcdef"},
				},
			},
			want: "0.20.3 (revision 1234567) (modified)",
		},
		{
			name: "module pseudo-version",
			info: &debug.BuildInfo{Main: debug.Module{Version: "v0.20.4-0.20261226195420-9e107b37b08e"}},
			want: "0.20.3 (revision 9e107b3)",
		},
		{
			name: "tag with a prerelease suffix",
			info: &debug.BuildInfo{Main: debug.Module{Version: "v0.20.3-rc.1"}},
			want: "0.20.3 (revision unknown)",
		},
		{
			name: "unstamped source build",
			info: &debug.BuildInfo{Main: debug.Module{Version: "(devel)"}},
			want: "0.20.3 (revision unknown)",
		},
		{
			name: "short revision",
			info: &debug.BuildInfo{Settings: []debug.BuildSetting{
				{Key: "vcs.revision", Value: "abc"},
			}},
			want: "0.20.3 (revision abc)",
		},
		{
			name: "no build info",
			want: "0.20.3 (revision unknown)",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := buildFullVersion("0.20.3", tc.info); got != tc.want {
				t.Errorf("buildFullVersion() = %q, want %q", got, tc.want)
			}
		})
	}
}
