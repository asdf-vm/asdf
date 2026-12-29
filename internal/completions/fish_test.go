package completions

import (
	"io"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestFishCompletionCandidates(t *testing.T) {
	fish, err := exec.LookPath("fish")
	if err != nil {
		t.Skip("fish is not installed")
	}

	file, found := Get("fish")
	require.True(t, found)
	t.Cleanup(func() { require.NoError(t, file.Close()) })
	completion, err := io.ReadAll(file)
	require.NoError(t, err)

	// Fish runs the real completion functions. Stub the asdf inventory so the
	// test does not depend on installed tools or the plugin index.
	script := "set -g fish_complete_path\n" + string(completion) + `
function asdf
    switch (string join ' ' -- $argv)
        case 'plugin list'
            printf '%s\n' exampleone exampletwo
        case 'plugin list all'
            printf '%s\n' 'available https://example.com/available.git' 'other-available https://example.com/other-available.git' 'exampleone *https://example.com/exampleone.git'
    end
end
complete -C "$argv[1]"
`

	for _, tc := range []struct {
		line string
		want []string
	}{
		{"asdf pl", []string{"plugin"}},
		{"asdf plugin ", []string{"add", "list", "remove", "update"}},
		{"asdf plugin list ", []string{"all"}},
		{"asdf plugin list --", []string{"--refs", "--urls"}},
		{"asdf plugin list --urls --r", []string{"--refs"}},
		{"asdf plugin list all ", nil},
		{"asdf plugin list all --", nil},
		{"asdf plugin add ", []string{"available", "other-available"}},
		{"asdf plugin add available ", []string{"https://example.com/available.git"}},
		{"asdf plugin remove ", []string{"exampleone", "exampletwo"}},
		{"asdf plugin update ", []string{"--all", "exampleone", "exampletwo"}},
		{"asdf list ", []string{"all", "exampleone", "exampletwo"}},
		{"asdf list all ", []string{"exampleone", "exampletwo"}},
		{"asdf list exampleone ", nil},
	} {
		t.Run(strings.TrimSpace(tc.line), func(t *testing.T) {
			home := t.TempDir()
			cmd := exec.Command(fish, "--no-config", "-c", script, tc.line)
			cmd.Dir = t.TempDir()
			cmd.Env = append(cmd.Environ(),
				"HOME="+home,
				"XDG_CONFIG_HOME="+filepath.Join(home, "config"),
				"XDG_DATA_HOME="+filepath.Join(home, "data"),
				"XDG_CACHE_HOME="+filepath.Join(home, "cache"),
				"ASDF_DATA_DIR="+filepath.Join(home, "asdf"),
			)
			output, err := cmd.CombinedOutput()
			require.NoError(t, err, "%s", output)

			var candidates []string
			for _, line := range strings.Split(strings.TrimSpace(string(output)), "\n") {
				if line == "" {
					continue
				}
				candidate, _, _ := strings.Cut(line, "\t")
				candidates = append(candidates, candidate)
			}
			slices.Sort(candidates)
			require.Equal(t, tc.want, candidates)
		})
	}
}
