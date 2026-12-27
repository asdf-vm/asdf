package cli

import (
	"io"
	"log"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/asdf-vm/asdf/internal/config"
	"github.com/asdf-vm/asdf/internal/installs"
	"github.com/asdf-vm/asdf/internal/plugins"
	"github.com/asdf-vm/asdf/internal/repotest"
	"github.com/asdf-vm/asdf/internal/toolversions"
	"github.com/asdf-vm/asdf/internal/versions"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestReinstallCommand(t *testing.T) {
	logger := log.New(io.Discard, "", 0)

	setup := func(t *testing.T) (config.Config, plugins.Plugin) {
		t.Helper()

		dataDir := t.TempDir()
		workDir := t.TempDir()
		t.Setenv("ASDF_DATA_DIR", dataDir)
		t.Setenv("ASDF_CONFIG_FILE", filepath.Join(dataDir, "asdfrc"))
		t.Setenv("HOME", workDir)

		conf, err := config.LoadConfig()
		require.NoError(t, err)
		conf.DataDir = dataDir

		_, err = repotest.InstallPlugin("dummy_plugin", dataDir, "dummy")
		require.NoError(t, err)

		t.Chdir(workDir)
		return conf, plugins.New(conf, "dummy")
	}

	t.Run("reinstalls explicit version", func(t *testing.T) {
		conf, plugin := setup(t)
		require.NoError(t, versions.InstallOneVersion(conf, plugin, "1.0.0", false, io.Discard, io.Discard))

		installDir := installs.InstallPath(conf, plugin, toolversions.Parse("1.0.0"))
		marker := filepath.Join(installDir, "marker")
		require.NoError(t, os.WriteFile(marker, []byte("stale"), 0o644))

		require.NoError(t, reinstallCommand(logger, "dummy", "1.0.0", false))
		assert.True(t, installs.IsInstalled(conf, plugin, toolversions.Parse("1.0.0")))
		_, err := os.Stat(marker)
		assert.ErrorIs(t, err, os.ErrNotExist)
	})

	t.Run("reinstalls version from .tool-versions when version omitted", func(t *testing.T) {
		conf, plugin := setup(t)
		require.NoError(t, os.WriteFile(".tool-versions", []byte("dummy 1.0.0\n"), 0o666))
		require.NoError(t, versions.InstallOneVersion(conf, plugin, "1.0.0", false, io.Discard, io.Discard))

		require.NoError(t, reinstallCommand(logger, "dummy", "", false))
		assert.True(t, installs.IsInstalled(conf, plugin, toolversions.Parse("1.0.0")))
	})

	t.Run("reinstalls all tools from .tool-versions when tool omitted", func(t *testing.T) {
		conf, plugin := setup(t)
		require.NoError(t, os.WriteFile(".tool-versions", []byte("dummy 1.0.0\n"), 0o666))
		require.NoError(t, versions.InstallOneVersion(conf, plugin, "1.0.0", false, io.Discard, io.Discard))

		require.NoError(t, reinstallCommand(logger, "", "", false))
		assert.True(t, installs.IsInstalled(conf, plugin, toolversions.Parse("1.0.0")))
	})

	t.Run("wires keepDownload when tool omitted", func(t *testing.T) {
		conf, plugin := setup(t)
		require.NoError(t, os.WriteFile(".tool-versions", []byte("dummy 1.0.0\n"), 0o666))
		require.NoError(t, versions.InstallOneVersion(conf, plugin, "1.0.0", false, io.Discard, io.Discard))

		downloadDir := installs.DownloadPath(conf, plugin, toolversions.Parse("1.0.0"))

		require.NoError(t, reinstallCommand(logger, "", "", true))
		_, err := os.Stat(downloadDir)
		assert.NoError(t, err, "download dir should be kept when keepDownload is true")

		require.NoError(t, reinstallCommand(logger, "", "", false))
		_, err = os.Stat(downloadDir)
		assert.ErrorIs(t, err, os.ErrNotExist, "download dir should be removed when keepDownload is false")
	})

	t.Run("asdf list does not show backup during reinstall", func(t *testing.T) {
		conf, plugin := setup(t)
		require.NoError(t, os.WriteFile(".tool-versions", []byte("dummy 1.0.0\n"), 0o666))
		require.NoError(t, versions.InstallOneVersion(conf, plugin, "1.0.0", false, io.Discard, io.Discard))

		syncDir := t.TempDir()
		startedFile := filepath.Join(syncDir, "started")
		proceedFile := filepath.Join(syncDir, "proceed")
		installScript := filepath.Join(plugin.Dir, "bin", "install")
		origScript, err := os.ReadFile(installScript)
		require.NoError(t, err)

		wrapped := "#!/usr/bin/env bash\ntouch \"" + startedFile + "\"\nwhile [ ! -f \"" + proceedFile + "\" ]; do sleep 0.01; done\n" + string(origScript) + "\n"
		require.NoError(t, os.WriteFile(installScript, []byte(wrapped), 0o755))

		done := make(chan error, 1)
		go func() {
			done <- reinstallCommand(logger, "dummy", "1.0.0", false)
		}()

		require.Eventually(t, func() bool {
			_, statErr := os.Stat(startedFile)
			return statErr == nil
		}, 5*time.Second, 10*time.Millisecond)

		installed, listErr := installs.Installed(conf, plugin)
		require.NoError(t, listErr)
		assert.Empty(t, installed)

		require.NoError(t, os.WriteFile(proceedFile, []byte("go"), 0o644))
		require.NoError(t, <-done)

		// Even if a backup directory is left behind in installs/ after a crash,
		// `asdf list` must not include it.
		leftoverBackup, err := os.MkdirTemp(filepath.Join(conf.DataDir, "installs"), ".reinstall-*")
		require.NoError(t, err)
		t.Cleanup(func() { _ = os.RemoveAll(leftoverBackup) })

		out := captureStdout(t, func() {
			assert.NoError(t, listCommand(logger, "dummy", "", ""))
		})
		assert.NotContains(t, out, ".reinstall-")
		assert.Contains(t, out, "1.0.0")
	})
}
