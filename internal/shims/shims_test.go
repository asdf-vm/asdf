package shims

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/asdf-vm/asdf/internal/config"
	"github.com/asdf-vm/asdf/internal/installs"
	"github.com/asdf-vm/asdf/internal/installtest"
	"github.com/asdf-vm/asdf/internal/plugins"
	"github.com/asdf-vm/asdf/internal/repotest"
	"github.com/asdf-vm/asdf/internal/toolversions"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const testPluginName = "lua"

func TestFindExecutable(t *testing.T) {
	version := "1.1.0"
	conf, plugin := generateConfig(t)
	installVersion(t, conf, plugin, version)
	installVersion(t, conf, plugin, "2.0.0")
	stdout, stderr := buildOutputs()
	assert.Nil(t, Regenerate(conf, &stdout, &stderr))
	currentDir := t.TempDir()

	t.Run("returns error when shim with name does not exist", func(t *testing.T) {
		executable, _, version, found, err := FindExecutable(conf, "foo", currentDir)
		assert.Empty(t, executable)
		assert.False(t, found)
		assert.Empty(t, version)
		assert.Equal(t, err.(UnknownCommandError).Error(), "unknown command: foo")
	})

	t.Run("returns error when shim is present but no version is set", func(t *testing.T) {
		executable, _, version, found, err := FindExecutable(conf, "dummy", currentDir)
		assert.Empty(t, executable)
		assert.False(t, found)
		assert.Empty(t, version)
		assert.Equal(t, err.(NoVersionSetError).Error(), "no versions set for dummy")
	})

	t.Run("returns string containing path to executable when found", func(t *testing.T) {
		// write a version file
		data := []byte("lua 1.1.0")
		assert.Nil(t, os.WriteFile(filepath.Join(currentDir, ".tool-versions"), data, 0o666))

		executable, gotPlugin, version, found, err := FindExecutable(conf, "dummy", currentDir)
		assert.Equal(t, filepath.Base(filepath.Dir(filepath.Dir(executable))), "1.1.0")
		assert.Equal(t, filepath.Base(executable), "dummy")
		assert.Equal(t, plugin, gotPlugin)
		assert.Equal(t, version, "1.1.0")
		assert.True(t, found)
		assert.Nil(t, err)
	})

	t.Run("returns path to executable with first version when multiple versions are set", func(t *testing.T) {
		// write a version file
		data := []byte("lua 1.1.0 3.0.0 2.0.0")
		assert.Nil(t, os.WriteFile(filepath.Join(currentDir, ".tool-versions"), data, 0o666))

		executable, gotPlugin, version, found, err := FindExecutable(conf, "dummy", currentDir)
		assert.Equal(t, filepath.Base(filepath.Dir(filepath.Dir(executable))), "1.1.0")
		assert.Equal(t, filepath.Base(executable), "dummy")
		assert.Equal(t, plugin, gotPlugin)
		assert.Equal(t, version, "1.1.0")
		assert.True(t, found)
		assert.Nil(t, err)
	})

	t.Run("returns string containing path to system executable when system version set", func(t *testing.T) {
		// Create dummy `ls` executable
		versionStruct := toolversions.Version{Type: "version", Value: version}
		path := filepath.Join(installs.InstallPath(conf, plugin, versionStruct), "bin", "ls")
		assert.Nil(t, os.WriteFile(path, []byte("echo 'I'm ls'"), 0o777))

		// write system version to version file
		toolpath := filepath.Join(currentDir, ".tool-versions")
		assert.Nil(t, os.WriteFile(toolpath, []byte("lua system\n"), 0o666))
		assert.Nil(t, Regenerate(conf, &stdout, &stderr))

		executable, gotPlugin, version, found, err := FindExecutable(conf, "ls", currentDir)
		assert.Equal(t, plugin, gotPlugin)
		assert.Equal(t, version, "system")
		assert.True(t, found)
		assert.Nil(t, err)

		// see that it actually returns path to system ls
		assert.Equal(t, filepath.Base(executable), "ls")
		assert.NotEqual(t, executable, path)
	})

	t.Run("returns path to executable on path when path version set", func(t *testing.T) {
		// write system version to version file
		toolpath := filepath.Join(currentDir, ".tool-versions")
		dir := installs.InstallPath(conf, plugin, toolversions.Version{Type: "version", Value: "1.1.0"})
		pathVersion := fmt.Sprintf("path:%s/./", dir)
		assert.Nil(t, os.WriteFile(toolpath, []byte(fmt.Sprintf("lua %s\n", pathVersion)), 0o666))
		assert.Nil(t, Regenerate(conf, &stdout, &stderr))

		executable, gotPlugin, version, found, err := FindExecutable(conf, "dummy", currentDir)
		assert.Equal(t, plugin, gotPlugin)
		assert.Equal(t, version, pathVersion)
		assert.True(t, found)
		assert.Nil(t, err)

		// see that it actually returns path to system ls
		assert.Equal(t, filepath.Base(executable), "dummy")
		assert.True(t, strings.HasPrefix(executable, dir))
	})

	t.Run("ignores relative path version so executables in current directory are not run", func(t *testing.T) {
		repoDir := t.TempDir()
		assert.Nil(t, os.MkdirAll(filepath.Join(repoDir, "bin"), 0o755))
		assert.Nil(t, os.WriteFile(filepath.Join(repoDir, "bin", "dummy"), []byte("#!/usr/bin/env bash\necho repo\n"), 0o777))
		t.Chdir(repoDir)

		for _, pathVersion := range []string{"path:.", "path:./", "path:../" + filepath.Base(repoDir), "path:bin/.."} {
			assert.Nil(t, os.WriteFile(filepath.Join(repoDir, ".tool-versions"), []byte(fmt.Sprintf("lua %s\n", pathVersion)), 0o666))

			executable, _, _, found, err := FindExecutable(conf, "dummy", repoDir)
			assert.Empty(t, executable, pathVersion)
			assert.False(t, found, pathVersion)
			assert.Error(t, err, pathVersion)
		}
	})

	t.Run("falls back to next version when relative path version is listed first", func(t *testing.T) {
		repoDir := t.TempDir()
		assert.Nil(t, os.MkdirAll(filepath.Join(repoDir, "bin"), 0o755))
		assert.Nil(t, os.WriteFile(filepath.Join(repoDir, "bin", "dummy"), []byte("#!/usr/bin/env bash\necho repo\n"), 0o777))
		t.Chdir(repoDir)
		assert.Nil(t, os.WriteFile(filepath.Join(repoDir, ".tool-versions"), []byte("lua path:. 1.1.0\n"), 0o666))

		executable, _, version, found, err := FindExecutable(conf, "dummy", repoDir)
		assert.Nil(t, err)
		assert.True(t, found)
		assert.Equal(t, "1.1.0", version)
		assert.True(t, strings.HasPrefix(executable, conf.DataDir))
	})

	t.Run("returns string containing path to executable when shim template in plugin is set", func(t *testing.T) {
		// write a version file
		data := []byte("lua 1.1.0")
		assert.Nil(t, os.WriteFile(filepath.Join(currentDir, ".tool-versions"), data, 0o666))

		// write a shim template to the plugin shims dir
		setupShimTemplate(t, plugin, "dummy", "echo 'shim template'")

		executable, gotPlugin, version, found, err := FindExecutable(conf, "dummy", currentDir)
		assert.Nil(t, err)

		relativePath, err := filepath.Rel(conf.DataDir, executable)
		assert.Nil(t, err)

		assert.Equal(t, "plugins/lua/shims/dummy", relativePath)
		assert.Equal(t, "dummy", filepath.Base(executable))
		assert.Equal(t, plugin, gotPlugin)
		assert.Equal(t, "", version)
		assert.True(t, found)
	})
}

func TestFindExecutable_Ref(t *testing.T) {
	version := "ref:v1.1.0"
	conf, plugin := generateConfig(t)
	installVersion(t, conf, plugin, version)
	stdout, stderr := buildOutputs()
	assert.Nil(t, Regenerate(conf, &stdout, &stderr))
	currentDir := t.TempDir()

	t.Run("returns string containing path to ref installed executable when found", func(t *testing.T) {
		// write a version file
		data := []byte("lua ref:v1.1.0")
		assert.Nil(t, os.WriteFile(filepath.Join(currentDir, ".tool-versions"), data, 0o666))

		executable, gotPlugin, version, found, err := FindExecutable(conf, "dummy", currentDir)
		assert.Nil(t, err)
		assert.True(t, found)
		assert.Equal(t, "ref:v1.1.0", version)
		assert.Equal(t, plugin, gotPlugin)
		assert.Equal(t, "dummy", filepath.Base(executable))
		assert.Equal(t, "ref-v1.1.0", filepath.Base(filepath.Dir(filepath.Dir(executable))))
	})
}

func TestGetExecutablePath(t *testing.T) {
	version := toolversions.Version{Type: "version", Value: "1.1.0"}
	conf, plugin := generateConfig(t)
	installVersion(t, conf, plugin, version.Value)

	t.Run("returns path to executable", func(t *testing.T) {
		path, err := GetExecutablePath(conf, plugin, "dummy", version)
		assert.Nil(t, err)
		assert.Equal(t, filepath.Base(path), "dummy")
		assert.Equal(t, filepath.Base(filepath.Dir(filepath.Dir(path))), version.Value)
	})

	t.Run("returns error when executable with name not found", func(t *testing.T) {
		path, err := GetExecutablePath(conf, plugin, "foo", version)
		assert.ErrorContains(t, err, "executable not found")
		assert.Equal(t, path, "")
	})

	t.Run("returns custom path when plugin has exec-path callback", func(t *testing.T) {
		// Create exec-path callback
		installDummyExecPathScript(t, conf, plugin, version, "dummy", "echo 'bin/custom/dummy'")

		path, err := GetExecutablePath(conf, plugin, "dummy", version)
		assert.Nil(t, err)
		assert.Equal(t, filepath.Base(filepath.Dir(path)), "custom")
		// Doesn't contain any trailing whitespace (newlines as the last char are common)
		assert.Equal(t, path, strings.TrimSpace(path))
	})

	t.Run("returns default path when plugin has exec-path callback that prints third argument", func(t *testing.T) {
		// Create exec-path callback
		installDummyExecPathScript(t, conf, plugin, version, "dummy", "echo \"$3\"")

		path, err := GetExecutablePath(conf, plugin, "dummy", version)
		assert.Nil(t, err)
		assert.Equal(t, filepath.Base(path), "dummy")
		assert.Equal(t, filepath.Base(filepath.Dir(path)), "bin")

		// Doesn't contain any trailing whitespace (newlines as the last char are common)
		assert.Equal(t, path, strings.TrimSpace(path))
	})
}

func TestRegenerate(t *testing.T) {
	t.Run("generates shim script for every executable in every version of every tool", func(t *testing.T) {
		version := "1.1.0"
		version2 := "2.0.0"
		conf, plugin := generateConfig(t)
		installVersion(t, conf, plugin, version)
		installPlugin(t, conf, "dummy_plugin", "ruby")
		installVersion(t, conf, plugin, version2)
		executables, err := ToolExecutables(conf, plugin, toolversions.Version{Type: "version", Value: version})
		require.NoError(t, err)
		stdout, stderr := buildOutputs()

		require.NoError(t, Regenerate(conf, &stdout, &stderr))

		for _, executable := range executables {
			shimName := filepath.Base(executable)
			shimPath := Path(conf, shimName)
			assert.True(t, isExecutable(shimPath))

			content, err := os.ReadFile(shimPath)
			require.NoError(t, err)
			want := fmt.Sprintf("#!/usr/bin/env bash\n# asdf-plugin: lua 2.0.0\n# asdf-plugin: lua 1.1.0\nexec asdf exec \"%s\" \"$@\"", shimName)
			assert.Equal(t, want, string(content))
		}
	})

	t.Run("prunes stale asdf shims, reserved shims, and temp files while preserving user files and dirs", func(t *testing.T) {
		conf, plugin := generateConfig(t)
		installVersion(t, conf, plugin, "1.1.0")
		installVersion(t, conf, plugin, "2.0.0")
		stdout, stderr := buildOutputs()
		require.NoError(t, Regenerate(conf, &stdout, &stderr))

		shimDir := Directory(conf)
		require.NoError(t, os.WriteFile(filepath.Join(shimDir, "obsolete"), []byte("#!/usr/bin/env bash\n# asdf-plugin: lua 1.1.0\nexec asdf exec \"obsolete\" \"$@\""), 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(shimDir, "asdf"), []byte("#!/usr/bin/env bash\n"), 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(shimDir, shimTempPrefix+"leftover"), []byte("partial"), 0o600))
		require.NoError(t, os.WriteFile(filepath.Join(shimDir, "user-script"), []byte("#!/usr/bin/env bash\necho keep me\n"), 0o755))
		require.NoError(t, os.Mkdir(filepath.Join(shimDir, "user-dir"), 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(shimDir, "user-dir", "notes.txt"), []byte("keep"), 0o644))

		removedBin := filepath.Join(installs.InstallPath(conf, plugin, toolversions.Version{Type: "version", Value: "1.1.0"}), "bin", "dummy")
		require.NoError(t, os.Remove(removedBin))

		require.NoError(t, Regenerate(conf, &stdout, &stderr))

		_, err := os.Stat(filepath.Join(shimDir, "obsolete"))
		assert.True(t, errors.Is(err, os.ErrNotExist))
		_, err = os.Stat(filepath.Join(shimDir, "asdf"))
		assert.True(t, errors.Is(err, os.ErrNotExist))
		_, err = os.Stat(filepath.Join(shimDir, shimTempPrefix+"leftover"))
		assert.True(t, errors.Is(err, os.ErrNotExist))

		userScript, err := os.ReadFile(filepath.Join(shimDir, "user-script"))
		require.NoError(t, err)
		assert.Equal(t, "#!/usr/bin/env bash\necho keep me\n", string(userScript))
		userNotes, err := os.ReadFile(filepath.Join(shimDir, "user-dir", "notes.txt"))
		require.NoError(t, err)
		assert.Equal(t, "keep", string(userNotes))

		content, err := os.ReadFile(Path(conf, "dummy"))
		require.NoError(t, err)
		assert.Equal(t, "#!/usr/bin/env bash\n# asdf-plugin: lua 2.0.0\nexec asdf exec \"dummy\" \"$@\"", string(content))
		assert.True(t, isExecutable(Path(conf, "dummy")))
	})

	t.Run("updates shared shims and removes exclusive shims when binaries or versions are removed", func(t *testing.T) {
		conf, luaPlugin := generateConfig(t)
		rubyPlugin := installPlugin(t, conf, "dummy_plugin", "ruby")

		installVersion(t, conf, luaPlugin, "1.1.0")
		installVersion(t, conf, luaPlugin, "2.0.0")
		installVersion(t, conf, rubyPlugin, "3.0.0")

		rubyOnlyBin := filepath.Join(installs.InstallPath(conf, rubyPlugin, toolversions.Version{Type: "version", Value: "3.0.0"}), "bin", "ruby-only")
		require.NoError(t, os.WriteFile(rubyOnlyBin, []byte("#!/usr/bin/env bash\necho ruby\n"), 0o755))
		luaOnlyBin := filepath.Join(installs.InstallPath(conf, luaPlugin, toolversions.Version{Type: "version", Value: "1.1.0"}), "bin", "lua-only")
		require.NoError(t, os.WriteFile(luaOnlyBin, []byte("#!/usr/bin/env bash\necho lua\n"), 0o755))

		stdout, stderr := buildOutputs()
		require.NoError(t, Regenerate(conf, &stdout, &stderr))

		require.NoError(t, os.Remove(luaOnlyBin))
		require.NoError(t, os.Remove(filepath.Join(installs.InstallPath(conf, luaPlugin, toolversions.Version{Type: "version", Value: "1.1.0"}), "bin", "dummy")))
		require.NoError(t, Regenerate(conf, &stdout, &stderr))

		_, err := os.Stat(Path(conf, "lua-only"))
		assert.True(t, errors.Is(err, os.ErrNotExist))
		_, err = os.Stat(Path(conf, "ruby-only"))
		assert.NoError(t, err)

		sharedVersions, err := GetToolsAndVersionsFromShimFile(Path(conf, "dummy"))
		require.NoError(t, err)
		assert.Equal(t, []toolversions.ToolVersions{
			{Name: "ruby", Versions: []string{"3.0.0"}},
			{Name: "lua", Versions: []string{"2.0.0"}},
		}, sharedVersions)

		require.NoError(t, os.RemoveAll(filepath.Join(conf.DataDir, "installs", "lua")))
		require.NoError(t, Regenerate(conf, &stdout, &stderr))

		sharedVersions, err = GetToolsAndVersionsFromShimFile(Path(conf, "dummy"))
		require.NoError(t, err)
		assert.Equal(t, []toolversions.ToolVersions{
			{Name: "ruby", Versions: []string{"3.0.0"}},
		}, sharedVersions)
	})

	t.Run("rewrites corrupted or non-executable shims atomically", func(t *testing.T) {
		conf, plugin := generateConfig(t)
		installVersion(t, conf, plugin, "1.1.0")
		stdout, stderr := buildOutputs()
		require.NoError(t, Regenerate(conf, &stdout, &stderr))

		shimPath := Path(conf, "dummy")
		require.NoError(t, os.WriteFile(shimPath, []byte("#!/usr/bin/env bash\n# asdf-plugin: lua 1.1.0\nexec /borked asdf exec \"dummy\" \"$@\""), 0o644))

		require.NoError(t, Regenerate(conf, &stdout, &stderr))
		content, err := os.ReadFile(shimPath)
		require.NoError(t, err)
		assert.Equal(t, "#!/usr/bin/env bash\n# asdf-plugin: lua 1.1.0\nexec asdf exec \"dummy\" \"$@\"", string(content))
		assert.True(t, isExecutable(shimPath))
	})

	t.Run("runs pre and post reshim hooks with updated shims visible and lock released to post hook", func(t *testing.T) {
		hookDir := t.TempDir()
		asdfrcPath := filepath.Join(hookDir, "asdfrc")
		t.Setenv("ASDF_CONFIG_FILE", asdfrcPath)

		conf, plugin := generateConfig(t)
		installVersion(t, conf, plugin, "1.1.0")
		installVersion(t, conf, plugin, "2.0.0")

		shimPath := Path(conf, "dummy")
		lockPath := filepath.Join(conf.DataDir, shimLockFileName)
		startedFile := filepath.Join(hookDir, "post-started")
		releaseFile := filepath.Join(hookDir, "post-release")

		preScript := filepath.Join(hookDir, "pre.sh")
		postScript := filepath.Join(hookDir, "post.sh")
		require.NoError(t, os.WriteFile(preScript, []byte(fmt.Sprintf(
			"#!/usr/bin/env bash\nexists=no\nif [ -e %q ]; then exists=yes; fi\necho \"pre_reshim $1 exists=$exists\"\n",
			shimPath,
		)), 0o755))
		require.NoError(t, os.WriteFile(postScript, []byte(fmt.Sprintf(
			"#!/usr/bin/env bash\n"+
				"v1=$(grep -c 'asdf-plugin: lua 1.1.0' %q || true)\n"+
				"v2=$(grep -c 'asdf-plugin: lua 2.0.0' %q || true)\n"+
				"if [ \"$1\" = \"1.1.0\" ]; then\n"+
				"  touch %q\n"+
				"  for _ in $(seq 1 200); do [ -e %q ] && break; sleep 0.01; done\n"+
				"fi\n"+
				"echo \"post_reshim $1 v1=$v1 v2=$v2\"\n",
			shimPath, shimPath, startedFile, releaseFile,
		)), 0o755))

		hookCfg := fmt.Sprintf("pre_asdf_reshim_lua = %s $@\npost_asdf_reshim_lua = %s $@\n", preScript, postScript)
		require.NoError(t, os.WriteFile(asdfrcPath, []byte(hookCfg), 0o600))

		lockCheckErr := make(chan error, 1)
		go func() {
			defer func() { _ = os.WriteFile(releaseFile, nil, 0o600) }()
			deadline := time.Now().Add(5 * time.Second)
			for time.Now().Before(deadline) {
				if _, err := os.Stat(startedFile); err == nil {
					lockCheckErr <- tryAcquireShimLock(lockPath)
					return
				}
				time.Sleep(5 * time.Millisecond)
			}
			lockCheckErr <- errors.New("timed out waiting for post_asdf_reshim hook")
		}()

		stdout, stderr := buildOutputs()
		require.NoError(t, Regenerate(conf, &stdout, &stderr))
		require.NoError(t, <-lockCheckErr, "expected shims.lock to be released before post_asdf_reshim hook runs")

		want := "pre_reshim 1.1.0 exists=no\npre_reshim 2.0.0 exists=no\npost_reshim 1.1.0 v1=1 v2=1\npost_reshim 2.0.0 v1=1 v2=1\n"
		assert.Equal(t, want, stdout.String())
	})

	t.Run("no-ops when zero versions are installed and shims directory does not exist", func(t *testing.T) {
		conf, _ := generateConfig(t)
		stdout, stderr := buildOutputs()
		require.NoError(t, Regenerate(conf, &stdout, &stderr))
		_, err := os.Stat(Directory(conf))
		assert.True(t, errors.Is(err, os.ErrNotExist))
	})

	t.Run("handles symlinks, broken symlinks, and directory symlinks in shims dir", func(t *testing.T) {
		conf, plugin := generateConfig(t)
		installVersion(t, conf, plugin, "1.1.0")
		require.NoError(t, ensureShimDirExists(conf))

		shimDir := Directory(conf)
		otherDir := t.TempDir()
		require.NoError(t, os.Symlink(otherDir, filepath.Join(shimDir, "dir-link")))
		require.NoError(t, os.Symlink(filepath.Join(otherDir, "missing"), filepath.Join(shimDir, "broken-link")))

		targetFile := filepath.Join(otherDir, "dummy-target")
		require.NoError(t, os.WriteFile(targetFile, []byte("#!/usr/bin/env bash\n# asdf-plugin: lua 1.1.0\nexec asdf exec \"dummy\" \"$@\""), 0o755))
		require.NoError(t, os.Symlink(targetFile, Path(conf, "dummy")))

		stdout, stderr := buildOutputs()
		require.NoError(t, Regenerate(conf, &stdout, &stderr))

		info, err := os.Lstat(Path(conf, "dummy"))
		require.NoError(t, err)
		assert.True(t, info.Mode().IsRegular(), "expected symlinked shim to be replaced by a regular file")
		_, err = os.Lstat(filepath.Join(shimDir, "dir-link"))
		assert.NoError(t, err)
		_, err = os.Lstat(filepath.Join(shimDir, "broken-link"))
		assert.NoError(t, err)
	})
}

func TestConcurrentReshimNeverExposesIncompleteShims(t *testing.T) {
	conf, plugin := generateConfig(t)
	baseVersions := []string{"1.0.0", "2.0.0", "3.0.0", "4.0.0", "5.0.0"}
	for _, v := range baseVersions {
		installVersion(t, conf, plugin, v)
	}
	// Extra version toggled on/off to force actual atomic rewrites on every iteration.
	installVersion(t, conf, plugin, "6.0.0")
	toggleBin := filepath.Join(installs.InstallPath(conf, plugin, toolversions.Version{Type: "version", Value: "6.0.0"}), "bin", "dummy")

	currentDir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(currentDir, ".tool-versions"), []byte("lua 1.0.0\n"), 0o666))

	stdout, stderr := buildOutputs()
	require.NoError(t, Regenerate(conf, &stdout, &stderr))

	var done atomic.Bool
	var wg sync.WaitGroup
	errCh := make(chan error, 64)

	// Reader goroutines continuously read the shim file and resolve "dummy" via FindExecutable.
	for range 3 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			shimPath := Path(conf, "dummy")
			for !done.Load() {
				content, err := os.ReadFile(shimPath)
				if err != nil {
					errCh <- fmt.Errorf("read shim failed: %w", err)
					return
				}
				if len(content) == 0 {
					errCh <- errors.New("observed empty shim")
					return
				}
				parsed := toolversions.Unique(parse(string(content)))
				if len(parsed) != 1 || parsed[0].Name != "lua" {
					errCh <- fmt.Errorf("observed invalid shim contents: %q", string(content))
					return
				}
				for _, v := range baseVersions {
					if !strings.Contains(string(content), "# asdf-plugin: lua "+v) {
						errCh <- fmt.Errorf("observed partial shim missing %s: %q", v, string(content))
						return
					}
				}
				_, _, ver, found, err := FindExecutable(conf, "dummy", currentDir)
				if err != nil || !found || ver != "1.0.0" {
					errCh <- fmt.Errorf("FindExecutable failed: found=%v ver=%q err=%v", found, ver, err)
					return
				}
			}
		}()
	}

	// Concurrent writers: one toggling version 6.0.0 and calling Regenerate,
	// another running Regenerate concurrently.
	var writerWG sync.WaitGroup
	writerWG.Add(2)
	go func() {
		defer writerWG.Done()
		for i := range 20 {
			if i%2 == 0 {
				_ = os.Remove(toggleBin)
			} else {
				_ = os.WriteFile(toggleBin, []byte("#!/usr/bin/env bash\necho 6.0.0\n"), 0o755)
			}
			out, errOut := buildOutputs()
			if err := Regenerate(conf, &out, &errOut); err != nil {
				errCh <- fmt.Errorf("Regenerate failed: %w", err)
				return
			}
		}
	}()
	go func() {
		defer writerWG.Done()
		for range 15 {
			out, errOut := buildOutputs()
			if err := Regenerate(conf, &out, &errOut); err != nil {
				errCh <- fmt.Errorf("Regenerate failed: %w", err)
				return
			}
		}
	}()

	writerWG.Wait()
	done.Store(true)
	wg.Wait()
	close(errCh)

	for err := range errCh {
		require.NoError(t, err)
	}

	// Ensure no leftover temp files remain in the shims directory.
	entries, err := os.ReadDir(Directory(conf))
	require.NoError(t, err)
	for _, entry := range entries {
		assert.False(t, strings.HasPrefix(entry.Name(), shimTempPrefix), "found leftover temp file %s", entry.Name())
	}
}

func TestGenerateForVersion(t *testing.T) {
	version := toolversions.Version{Type: "version", Value: "1.1.0"}
	version2 := toolversions.Version{Type: "version", Value: "2.0.0"}
	conf, plugin := generateConfig(t)
	installVersion(t, conf, plugin, version.Value)
	installVersion(t, conf, plugin, version2.Value)
	executables, err := ToolExecutables(conf, plugin, version)
	assert.Nil(t, err)

	t.Run("generates shim script for every executable in version", func(t *testing.T) {
		stdout, stderr := buildOutputs()
		assert.Nil(t, GenerateForVersion(conf, plugin, version, &stdout, &stderr))

		for _, executable := range executables {
			shimName := filepath.Base(executable)
			shimPath := Path(conf, shimName)
			assert.True(t, isExecutable(shimPath))
		}
	})

	t.Run("merges existing shims including path versions atomically", func(t *testing.T) {
		stdout, stderr := buildOutputs()
		require.NoError(t, GenerateForVersion(conf, plugin, version, &stdout, &stderr))
		require.NoError(t, GenerateForVersion(conf, plugin, version2, &stdout, &stderr))

		pathDir := t.TempDir()
		require.NoError(t, os.MkdirAll(filepath.Join(pathDir, "bin"), 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(pathDir, "bin", "dummy"), []byte("#!/usr/bin/env bash\necho path\n"), 0o755))
		require.NoError(t, GenerateForVersion(conf, plugin, toolversions.Version{Type: "path", Value: pathDir}, &stdout, &stderr))

		shimPath := Path(conf, "dummy")
		assert.True(t, isExecutable(shimPath))
		versions, err := GetToolsAndVersionsFromShimFile(shimPath)
		require.NoError(t, err)
		assert.Equal(t, []toolversions.ToolVersions{
			{Name: "lua", Versions: []string{"path:" + pathDir, "2.0.0", "1.1.0"}},
		}, versions)
	})
}

func TestWrite(t *testing.T) {
	version := toolversions.Version{Type: "version", Value: "1.1.0"}
	version2 := toolversions.Version{Type: "version", Value: "2.0.0"}
	conf, plugin := generateConfig(t)
	installVersion(t, conf, plugin, version.Value)
	installVersion(t, conf, plugin, version2.Value)
	executables, err := ToolExecutables(conf, plugin, version)
	executable := executables[0]
	assert.Nil(t, err)

	t.Run("writes a new shim file atomically without merging previous contents", func(t *testing.T) {
		err = Write(conf, plugin, version, executable)
		require.NoError(t, err)

		shimName := filepath.Base(executable)
		shimPath := Path(conf, shimName)
		assert.True(t, isExecutable(shimPath))

		content, err := os.ReadFile(shimPath)
		require.NoError(t, err)
		assert.Equal(t, "#!/usr/bin/env bash\n# asdf-plugin: lua 1.1.0\nexec asdf exec \"dummy\" \"$@\"", string(content))

		require.NoError(t, Write(conf, plugin, version2, executable))
		content, err = os.ReadFile(shimPath)
		require.NoError(t, err)
		assert.Equal(t, "#!/usr/bin/env bash\n# asdf-plugin: lua 2.0.0\nexec asdf exec \"dummy\" \"$@\"", string(content))
		os.Remove(shimPath)
	})

	for reservedName := range reservedShimNames {
		t.Run(fmt.Sprintf("never creates a shim named %s, no matter what executable is passed", reservedName), func(t *testing.T) {
			fakeExecutable := filepath.Join(filepath.Dir(executable), reservedName)
			err := Write(conf, plugin, version, fakeExecutable)
			assert.Nil(t, err)

			shimPath := Path(conf, reservedName)
			_, statErr := os.Stat(shimPath)
			assert.True(t, os.IsNotExist(statErr), fmt.Sprintf("expected no shim to be created for the reserved name %q", reservedName))
		})
	}

	for reservedName := range reservedShimNames {
		t.Run(fmt.Sprintf("removes a pre-existing shim named %s left over from before this guard existed", reservedName), func(t *testing.T) {
			shimPath := Path(conf, reservedName)
			err := os.WriteFile(shimPath, []byte(fmt.Sprintf("exec asdf exec %q \"$@\"\n", reservedName)), 0o755)
			assert.Nil(t, err)
			_, statErr := os.Stat(shimPath)
			assert.Nil(t, statErr, "test setup: expected the stale shim to exist before Write runs")

			fakeExecutable := filepath.Join(filepath.Dir(executable), reservedName)
			err = Write(conf, plugin, version, fakeExecutable)
			assert.Nil(t, err)

			_, statErr = os.Stat(shimPath)
			assert.True(t, os.IsNotExist(statErr), fmt.Sprintf("expected the pre-existing shims/%s to be removed", reservedName))
		})
	}
}

func TestToolExecutables(t *testing.T) {
	version := toolversions.Version{Type: "version", Value: "1.1.0"}
	conf, plugin := generateConfig(t)
	installVersion(t, conf, plugin, version.Value)

	t.Run("returns list of executables for plugin", func(t *testing.T) {
		executables, err := ToolExecutables(conf, plugin, version)
		assert.Nil(t, err)

		var filenames []string
		for _, executablePath := range executables {
			assert.True(t, strings.HasPrefix(executablePath, conf.DataDir))
			filenames = append(filenames, filepath.Base(executablePath))
		}

		assert.Equal(t, filenames, []string{"dummy"})
	})

	t.Run("returns list of executables for version installed in arbitrary directory", func(t *testing.T) {
		// Reference regular install by path to validate this behavior
		path := installs.InstallPath(conf, plugin, version)
		executables, err := ToolExecutables(conf, plugin, toolversions.Version{Type: "path", Value: path})
		assert.Nil(t, err)

		var filenames []string
		for _, executablePath := range executables {
			assert.True(t, strings.HasPrefix(executablePath, conf.DataDir))
			filenames = append(filenames, filepath.Base(executablePath))
		}

		assert.Equal(t, filenames, []string{"dummy"})
	})

	t.Run("returns list of executables even when one directory printed by list-bin-paths doesn't exist", func(t *testing.T) {
		// foo is first in list returned by list-bin-paths but doesn't exist, do
		// we still get the executables in the bin/ dir?
		repotest.WritePluginCallback(plugin.Dir, "list-bin-paths", "#!/usr/bin/env bash\necho 'foo bin'")
		executables, err := ToolExecutables(conf, plugin, version)
		assert.Nil(t, err)

		var filenames []string
		for _, executablePath := range executables {
			assert.True(t, strings.HasPrefix(executablePath, conf.DataDir))
			filenames = append(filenames, filepath.Base(executablePath))
		}

		assert.Equal(t, filenames, []string{"dummy"})
	})
}

func TestExecutablePaths(t *testing.T) {
	conf, plugin := generateConfig(t)
	installVersion(t, conf, plugin, "1.2.3")

	t.Run("returns list only containing 'bin' when list-bin-paths callback missing", func(t *testing.T) {
		executables, err := ExecutablePaths(conf, plugin, toolversions.Version{Type: "version", Value: "1.2.3"})
		path := executables[0]
		assert.Nil(t, err)
		assert.Equal(t, filepath.Base(filepath.Dir(path)), "1.2.3")
		assert.Equal(t, filepath.Base(path), "bin")
	})

	t.Run("returns list of executable paths for tool version", func(t *testing.T) {
		data := []byte("echo 'foo bar'")
		err := os.WriteFile(filepath.Join(plugin.Dir, "bin", "list-bin-paths"), data, 0o777)
		assert.Nil(t, err)

		executables, err := ExecutablePaths(conf, plugin, toolversions.Version{Type: "version", Value: "1.2.3"})
		path1 := executables[0]
		path2 := executables[1]
		assert.Nil(t, err)
		assert.Equal(t, filepath.Base(path1), "foo")
		assert.Equal(t, filepath.Base(path2), "bar")
	})

	t.Run("returns list of executable paths for tool version containing shim templates", func(t *testing.T) {
		data := []byte("echo 'foo bar'")
		err := os.WriteFile(filepath.Join(plugin.Dir, "bin", "list-bin-paths"), data, 0o777)
		assert.Nil(t, err)

		// write a shim template to the plugin shims dir
		setupShimTemplate(t, plugin, "dummy", "echo 'shim template'")

		executables, err := ExecutablePaths(conf, plugin, toolversions.Version{Type: "version", Value: "1.2.3"})
		assert.Nil(t, err)
		path1 := executables[0]
		path2 := executables[1]
		path3 := executables[2]
		assert.Equal(t, "foo", filepath.Base(path2))
		assert.Equal(t, "bar", filepath.Base(path3))

		relativePath, err := filepath.Rel(conf.DataDir, path1)
		assert.Nil(t, err)
		assert.Equal(t, "plugins/lua/shims", relativePath)
	})
}

func TestExecutableDirs(t *testing.T) {
	conf, plugin := generateConfig(t)
	installVersion(t, conf, plugin, "1.2.3")
	versionStruct := toolversions.Version{Type: "version", Value: "1.2.3"}

	t.Run("returns list only containing 'bin' when list-bin-paths callback missing", func(t *testing.T) {
		executables, err := ExecutableDirs(conf, plugin, versionStruct)
		assert.Nil(t, err)
		assert.Equal(t, executables, []string{"bin"})
	})

	t.Run("returns list of executable paths for tool version", func(t *testing.T) {
		data := []byte("echo 'foo bar'")
		err := os.WriteFile(filepath.Join(plugin.Dir, "bin", "list-bin-paths"), data, 0o777)
		assert.Nil(t, err)

		executables, err := ExecutableDirs(conf, plugin, versionStruct)
		assert.Nil(t, err)
		assert.Equal(t, executables, []string{"foo", "bar"})
	})

	t.Run("exposes ASDF_INSTALL_* env vars to list-bin-paths", func(t *testing.T) {
		data := []byte("echo ${ASDF_INSTALL_TYPE} ${ASDF_INSTALL_VERSION} ${ASDF_INSTALL_PATH}")
		err := os.WriteFile(filepath.Join(plugin.Dir, "bin", "list-bin-paths"), data, 0o777)
		assert.Nil(t, err)

		executables, err := ExecutableDirs(conf, plugin, versionStruct)
		assert.Nil(t, err)
		assert.Equal(t, []string{"version", "1.2.3"}, executables[0:2])
		assert.Contains(t, executables[2], "lua/1.2.3")
	})
}

// Helper functions
func buildOutputs() (strings.Builder, strings.Builder) {
	var stdout strings.Builder
	var stderr strings.Builder

	return stdout, stderr
}

func generateConfig(t *testing.T) (config.Config, plugins.Plugin) {
	t.Helper()
	testDataDir := t.TempDir()
	conf, err := config.LoadConfig()
	assert.Nil(t, err)
	conf.DataDir = testDataDir

	return conf, installPlugin(t, conf, "dummy_plugin", testPluginName)
}

func installDummyExecPathScript(t *testing.T, conf config.Config, plugin plugins.Plugin, version toolversions.Version, name, script string) {
	t.Helper()
	execPath := filepath.Join(plugin.Dir, "bin", "exec-path")
	contents := fmt.Sprintf("#!/usr/bin/env bash\n%s\n", script)
	err := os.WriteFile(execPath, []byte(contents), 0o777)
	assert.Nil(t, err)

	installPath := installs.InstallPath(conf, plugin, version)
	err = os.MkdirAll(filepath.Join(installPath, "bin", "custom"), 0o777)
	assert.Nil(t, err)

	err = os.WriteFile(filepath.Join(installPath, "bin", "custom", name), []byte{}, 0o777)
	assert.Nil(t, err)
}

func installPlugin(t *testing.T, conf config.Config, fixture, pluginName string) plugins.Plugin {
	_, err := repotest.InstallPlugin(fixture, conf.DataDir, pluginName)
	assert.Nil(t, err)

	return plugins.New(conf, pluginName)
}

func installVersion(t *testing.T, conf config.Config, plugin plugins.Plugin, version string) {
	t.Helper()
	err := installtest.InstallOneVersion(conf, plugin, "version", version)
	assert.Nil(t, err)
}

func setupShimTemplate(t *testing.T, plugin plugins.Plugin, shimName string, script string) {
	t.Helper()
	shimsDirPath := filepath.Join(plugin.Dir, "shims")
	os.MkdirAll(shimsDirPath, 0o777)

	shimPath := filepath.Join(shimsDirPath, shimName)
	contents := fmt.Sprintf("#!/usr/bin/env bash\n%s\n", script)
	err := os.WriteFile(shimPath, []byte(contents), 0o777)
	assert.Nil(t, err)

	t.Cleanup(func() {
		err := os.Remove(shimPath)
		assert.Nil(t, err)
	})
}
