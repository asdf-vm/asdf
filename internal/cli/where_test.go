package cli

import (
	"io"
	"log"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func captureStdout(t *testing.T, fn func()) string {
	t.Helper()

	reader, writer, err := os.Pipe()
	require.NoError(t, err)

	original := os.Stdout
	os.Stdout = writer
	defer func() { os.Stdout = original }()

	fn()
	require.NoError(t, writer.Close())

	out, err := io.ReadAll(reader)
	require.NoError(t, err)

	return string(out)
}

func TestWhereCommand(t *testing.T) {
	logger := log.New(io.Discard, "", 0)

	setup := func(t *testing.T) (installDir string) {
		t.Helper()

		dataDir := t.TempDir()
		workDir := t.TempDir()
		t.Setenv("ASDF_DATA_DIR", dataDir)
		t.Setenv("ASDF_CONFIG_FILE", filepath.Join(dataDir, "asdfrc"))
		t.Setenv("HOME", workDir)
		t.Chdir(workDir)

		installDir = filepath.Join(dataDir, "installs", "dummy", "1.0")
		require.NoError(t, os.MkdirAll(filepath.Join(dataDir, "plugins", "dummy"), 0o777))
		require.NoError(t, os.MkdirAll(installDir, 0o777))

		return installDir
	}

	t.Run("output ends with a trailing newline", func(t *testing.T) {
		installDir := setup(t)

		out := captureStdout(t, func() {
			assert.NoError(t, whereCommand(logger, "dummy", "1.0"))
		})

		assert.Equal(t, installDir+"\n", out)
	})

	t.Run("output for current version ends with a trailing newline", func(t *testing.T) {
		installDir := setup(t)
		require.NoError(t, os.WriteFile(".tool-versions", []byte("dummy 1.0\n"), 0o666))

		out := captureStdout(t, func() {
			assert.NoError(t, whereCommand(logger, "dummy", ""))
		})

		assert.Equal(t, installDir+"\n", out)
	})

	t.Run("output for current ref version", func(t *testing.T) {
		installDir := setup(t)
		refInstallDir := filepath.Join(filepath.Dir(installDir), "ref-master")
		require.NoError(t, os.MkdirAll(refInstallDir, 0o777))
		require.NoError(t, os.WriteFile(".tool-versions", []byte("dummy ref:master\n"), 0o666))

		out := captureStdout(t, func() {
			assert.NoError(t, whereCommand(logger, "dummy", ""))
		})

		assert.Equal(t, refInstallDir+"\n", out)
	})

	t.Run("configured system version is an error", func(t *testing.T) {
		setup(t)
		require.NoError(t, os.WriteFile(".tool-versions", []byte("dummy system\n"), 0o666))

		out := captureStdout(t, func() {
			assert.EqualError(t, whereCommand(logger, "dummy", ""), "System version is selected")
		})

		assert.Empty(t, out)
	})
}
