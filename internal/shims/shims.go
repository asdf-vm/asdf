// Package shims manages writing and parsing of asdf shim scripts.
package shims

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/asdf-vm/asdf/internal/config"
	"github.com/asdf-vm/asdf/internal/hook"
	"github.com/asdf-vm/asdf/internal/installs"
	"github.com/asdf-vm/asdf/internal/paths"
	"github.com/asdf-vm/asdf/internal/plugins"
	"github.com/asdf-vm/asdf/internal/resolve"
	"github.com/asdf-vm/asdf/internal/toolversions"
	"golang.org/x/sys/unix"
)

const (
	shimDirName      = "shims"
	shimLockFileName = "shims.lock"
	shimTempPrefix   = ".asdf-shim-"
)

var reservedShimNames = map[string]bool{
	// shims named `asdf` must never be generated, since it would shadow the
	// same `asdf` command all asdf shims invoke under the hood.
	// See https://github.com/asdf-vm/asdf/issues/2166
	"asdf": true,
}

// UnknownCommandError is an error returned when a shim is not found
type UnknownCommandError struct {
	shim string
}

func (e UnknownCommandError) Error() string {
	return fmt.Sprintf("unknown command: %s", e.shim)
}

// NoVersionSetError is returned when shim is found but no version matches
type NoVersionSetError struct {
	shim string
}

func (e NoVersionSetError) Error() string {
	return fmt.Sprintf("no versions set for %s", e.shim)
}

// NoExecutableForPluginError is returned when a compatible version is found
// but no executable matching the name is located.
type NoExecutableForPluginError struct {
	shim     string
	tools    []string
	versions []string
}

func (e NoExecutableForPluginError) Error() string {
	return fmt.Sprintf("No %s executable found for %s %s", e.shim, strings.Join(e.tools, ", "), strings.Join(e.versions, ", "))
}

// FindExecutable takes a shim name and a current directory and returns the path
// to the executable that the shim resolves to.
func FindExecutable(conf config.Config, shimName, currentDirectory string) (path string, plugin plugins.Plugin, version string, found bool, err error) {
	shimPath := Path(conf, shimName)

	if _, err := os.Stat(shimPath); err != nil {
		return "", plugins.Plugin{}, "", false, UnknownCommandError{shim: shimName}
	}

	toolVersions, err := GetToolsAndVersionsFromShimFile(shimPath)
	if err != nil {
		return "", plugins.Plugin{}, "", false, err
	}

	existingPluginToolVersions := make(map[plugins.Plugin]resolve.ToolVersions)

	// loop over tools and check if the plugin for them still exists
	for _, shimToolVersion := range toolVersions {
		plugin := plugins.New(conf, shimToolVersion.Name)
		if plugin.Exists() == nil {
			// If a shim template is found, we can return it before looping through versions
			shimTemplate, err := plugin.ShimTemplatePath(shimName)
			if err == nil {
				return shimTemplate, plugin, "", true, nil
			}

			versions, found, err := resolve.Version(conf, plugin, currentDirectory)
			if err != nil {
				return "", plugins.Plugin{}, "", false, nil
			}

			if found {
				tempVersions := toolversions.Intersect(versions.Versions, shimToolVersion.Versions)

				if slices.Contains(versions.Versions, "system") {
					tempVersions = append(tempVersions, "system")
				}

				parsedVersions := toolversions.ParseSlice(versions.Versions)
				for _, parsedVersion := range parsedVersions {
					// Relative paths resolve against the current directory, which
					// would let a project run its own executables in place of the
					// tool's, so only absolute paths are accepted.
					if parsedVersion.Type == "path" && filepath.IsAbs(parsedVersion.Value) {
						tempVersions = append(tempVersions, toolversions.Format(parsedVersion))
					}
				}

				versions.Versions = tempVersions
				if len(versions.Versions) > 0 {
					existingPluginToolVersions[plugin] = versions
				}
			}
		}
	}

	if len(existingPluginToolVersions) == 0 {
		return "", plugins.Plugin{}, "", false, NoVersionSetError{shim: shimName}
	}

	for plugin, toolVersions := range existingPluginToolVersions {
		for _, version := range toolVersions.Versions {
			parsedVersion := toolversions.Parse(version)
			if parsedVersion.Type == "system" {
				if executablePath, found := SystemExecutableOnPath(conf, shimName); found {
					return executablePath, plugin, version, true, nil
				}

				break
			}

			if parsedVersion.Type == "path" {
				executablePath, err := GetExecutablePath(conf, plugin, shimName, parsedVersion)
				if err == nil {
					return executablePath, plugin, version, true, nil
				}

				break
			}

			executablePath, err := GetExecutablePath(conf, plugin, shimName, parsedVersion)
			if err == nil {
				return executablePath, plugin, version, true, nil
			}
		}
	}

	tools := []string{}
	versions := []string{}
	for plugin, toolVersions := range existingPluginToolVersions {
		tools = append(tools, plugin.Name)
		versions = append(versions, toolVersions.Versions...)
	}

	return "", plugins.Plugin{}, "", false, NoExecutableForPluginError{shim: shimName, tools: tools, versions: versions}
}

// SystemExecutableOnPath returns the path to the system executable if found,
// removes asdf shim directory from search
func SystemExecutableOnPath(conf config.Config, executableName string) (string, bool) {
	currentPath := os.Getenv("PATH")
	executablePath, err := ExecutableOnPath(paths.RemoveFromPath(currentPath, Directory(conf)), executableName)
	return executablePath, err == nil
}

// ExecutableOnPath returns the path to an executable if one is found on the
// provided paths. `path` must be in the same format as the `PATH` environment
// variable.
func ExecutableOnPath(path, command string) (string, error) {
	currentPath := os.Getenv("PATH")
	defer os.Setenv("PATH", currentPath)
	os.Setenv("PATH", path)
	return exec.LookPath(command)
}

// GetExecutablePath returns the path of the executable
func GetExecutablePath(conf config.Config, plugin plugins.Plugin, shimName string, version toolversions.Version) (string, error) {
	executables, err := ToolExecutables(conf, plugin, version)
	if err != nil {
		return "", err
	}

	executable := ""

	for _, executablePath := range executables {
		if filepath.Base(executablePath) == shimName {
			executable = executablePath
		}
	}

	path, err := getCustomExecutablePath(conf, plugin, shimName, version, executable)
	if err == nil {
		return path, err
	}

	if executable != "" {
		return executable, nil
	}

	return "", fmt.Errorf("executable not found")
}

// GetToolsAndVersionsFromShimFile takes a file path and parses out the tools
// and versions present in it and returns them as a slice containing info in
// ToolVersions structs.
func GetToolsAndVersionsFromShimFile(shimPath string) (versions []toolversions.ToolVersions, err error) {
	contents, err := os.ReadFile(shimPath)
	if err != nil {
		return versions, err
	}

	versions = parse(string(contents))
	versions = toolversions.Unique(versions)

	return versions, err
}

func getCustomExecutablePath(conf config.Config, plugin plugins.Plugin, shimName string, version toolversions.Version, executablePath string) (string, error) {
	var stdOut strings.Builder
	var stdErr strings.Builder

	installPath := installs.InstallPath(conf, plugin, version)
	env := map[string]string{"ASDF_INSTALL_TYPE": "version"}

	relativePath, err := filepath.Rel(installPath, executablePath)
	if err != nil {
		return "", err
	}

	err = plugin.RunCallback("exec-path", []string{installPath, shimName, relativePath}, env, &stdOut, &stdErr)
	if err != nil {
		return "", err
	}

	return filepath.Join(installPath, strings.TrimSpace(stdOut.String())), err
}

// RemoveAll removes all shim scripts
func RemoveAll(conf config.Config) error {
	unlock, err := acquireShimLock(conf)
	if err != nil {
		return err
	}
	defer unlock()

	shimDir := Directory(conf)
	entries, err := os.ReadDir(shimDir)
	if err != nil {
		if _, ok := err.(*fs.PathError); ok {
			// if directory doesn't exist we can just return because no shims can
			// possibly exist.
			return nil
		}
		return err
	}

	for _, entry := range entries {
		os.RemoveAll(filepath.Join(shimDir, entry.Name()))
	}

	return nil
}

// GenerateAll generates shims for all executables of every version of every
// plugin.
func GenerateAll(conf config.Config, stdOut io.Writer, stdErr io.Writer) error {
	return generateAll(conf, stdOut, stdErr, false)
}

// RegenerateAll atomically regenerates shims for all installed plugin versions
// and removes any stale shims that are no longer provided by any installed
// version.
func RegenerateAll(conf config.Config, stdOut io.Writer, stdErr io.Writer) error {
	return generateAll(conf, stdOut, stdErr, true)
}

// RegenerateForPlugin atomically regenerates shims for all installed versions
// of a single plugin, removing stale metadata or shims that belonged to that
// plugin while leaving shims for unrelated plugins untouched.
func RegenerateForPlugin(conf config.Config, plugin plugins.Plugin, stdOut io.Writer, stdErr io.Writer) error {
	hooks, err := runPreReshimHooksForPlugin(conf, plugin, stdOut, stdErr)
	if err != nil {
		return err
	}

	if err := regeneratePluginLocked(conf, plugin); err != nil {
		return err
	}

	return runPostReshimHooks(conf, hooks, stdOut, stdErr)
}

func regeneratePluginLocked(conf config.Config, plugin plugins.Plugin) error {
	unlock, err := acquireShimLock(conf)
	if err != nil {
		return err
	}
	defer unlock()

	desiredForPlugin := make(map[string][]toolversions.ToolVersions)
	if err := collectPluginShims(conf, plugin, desiredForPlugin); err != nil {
		return err
	}

	return applyPluginShimsLocked(conf, plugin, desiredForPlugin)
}

// GenerateForPluginVersions generates all shims for all installed versions of
// a tool.
func GenerateForPluginVersions(conf config.Config, plugin plugins.Plugin, stdOut io.Writer, stdErr io.Writer) error {
	installedVersions, err := installs.Installed(conf, plugin)
	if err != nil {
		return err
	}

	for _, version := range installedVersions {
		parsedVersion := toolversions.Parse(version)
		if err := GenerateForVersion(conf, plugin, parsedVersion, stdOut, stdErr); err != nil {
			return err
		}
	}
	return nil
}

// GenerateForVersion loops over all the executable files found for a tool and
// generates a shim for each one
func GenerateForVersion(conf config.Config, plugin plugins.Plugin, version toolversions.Version, stdOut io.Writer, stdErr io.Writer) error {
	err := hook.RunWithOutput(conf, fmt.Sprintf("pre_asdf_reshim_%s", plugin.Name), []string{toolversions.Format(version)}, stdOut, stdErr)
	if err != nil {
		return err
	}

	if err := withShimLock(conf, func() error {
		return generateForVersionLocked(conf, plugin, version)
	}); err != nil {
		return err
	}

	return hook.RunWithOutput(conf, fmt.Sprintf("post_asdf_reshim_%s", plugin.Name), []string{toolversions.Format(version)}, stdOut, stdErr)
}

func generateForVersionLocked(conf config.Config, plugin plugins.Plugin, version toolversions.Version) error {
	executables, err := ToolExecutables(conf, plugin, version)
	if err != nil {
		return err
	}

	for _, executablePath := range executables {
		if err := writeLocked(conf, plugin, version, executablePath); err != nil {
			return err
		}
	}

	return nil
}

// Write generates a shim script and writes it to disk atomically.
func Write(conf config.Config, plugin plugins.Plugin, version toolversions.Version, executablePath string) error {
	unlock, err := acquireShimLock(conf)
	if err != nil {
		return err
	}
	defer unlock()

	return writeLocked(conf, plugin, version, executablePath)
}

func writeLocked(conf config.Config, plugin plugins.Plugin, version toolversions.Version, executablePath string) error {
	shimName := filepath.Base(executablePath)
	if reservedShimNames[shimName] {
		// Remove any stale shim left over from before this guard existed.
		shimPath := Path(conf, shimName)
		if err := os.Remove(shimPath); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}

	err := ensureShimDirExists(conf)
	if err != nil {
		return err
	}

	shimPath := Path(conf, shimName)
	versions := []toolversions.ToolVersions{{Name: plugin.Name, Versions: []string{toolversions.Format(version)}}}

	if _, err := os.Stat(shimPath); err == nil {
		oldVersions, err := GetToolsAndVersionsFromShimFile(shimPath)
		if err != nil {
			return err
		}
		versions = toolversions.Unique(append(versions, oldVersions...))
	}

	return writeShimIfChanged(Directory(conf), shimName, []byte(encode(shimName, versions)))
}

type reshimHookTarget struct {
	plugin  plugins.Plugin
	version string
}

func generateAll(conf config.Config, stdOut io.Writer, stdErr io.Writer, pruneStale bool) error {
	pluginList, err := plugins.List(conf, false, false)
	if err != nil {
		return err
	}

	var hooks []reshimHookTarget
	for _, plugin := range pluginList {
		pluginHooks, err := runPreReshimHooksForPlugin(conf, plugin, stdOut, stdErr)
		if err != nil {
			return err
		}
		hooks = append(hooks, pluginHooks...)
	}

	if err := withShimLock(conf, func() error {
		lockedPlugins, err := plugins.List(conf, false, false)
		if err != nil {
			return err
		}

		desired := make(map[string][]toolversions.ToolVersions)
		for _, plugin := range lockedPlugins {
			if err := collectPluginShims(conf, plugin, desired); err != nil {
				return err
			}
		}

		return applyAllShimsLocked(conf, desired, pruneStale)
	}); err != nil {
		return err
	}

	return runPostReshimHooks(conf, hooks, stdOut, stdErr)
}

func withShimLock(conf config.Config, fn func() error) error {
	unlock, err := acquireShimLock(conf)
	if err != nil {
		return err
	}
	defer unlock()

	return fn()
}

func runPreReshimHooksForPlugin(conf config.Config, plugin plugins.Plugin, stdOut io.Writer, stdErr io.Writer) ([]reshimHookTarget, error) {
	installedVersions, err := installs.Installed(conf, plugin)
	if err != nil {
		return nil, err
	}

	hooks := make([]reshimHookTarget, 0, len(installedVersions))
	for _, version := range installedVersions {
		formattedVersion := toolversions.Format(toolversions.Parse(version))
		if err := hook.RunWithOutput(conf, fmt.Sprintf("pre_asdf_reshim_%s", plugin.Name), []string{formattedVersion}, stdOut, stdErr); err != nil {
			return nil, err
		}
		hooks = append(hooks, reshimHookTarget{plugin: plugin, version: formattedVersion})
	}

	return hooks, nil
}

func runPostReshimHooks(conf config.Config, hooks []reshimHookTarget, stdOut io.Writer, stdErr io.Writer) error {
	for _, h := range hooks {
		if err := hook.RunWithOutput(conf, fmt.Sprintf("post_asdf_reshim_%s", h.plugin.Name), []string{h.version}, stdOut, stdErr); err != nil {
			return err
		}
	}
	return nil
}

func collectPluginShims(conf config.Config, plugin plugins.Plugin, desired map[string][]toolversions.ToolVersions) error {
	installedVersions, err := installs.Installed(conf, plugin)
	if err != nil {
		return err
	}

	for _, version := range installedVersions {
		parsedVersion := toolversions.Parse(version)
		formattedVersion := toolversions.Format(parsedVersion)

		executables, err := ToolExecutables(conf, plugin, parsedVersion)
		if err != nil {
			return err
		}

		for _, executablePath := range executables {
			shimName := filepath.Base(executablePath)
			if reservedShimNames[shimName] {
				continue
			}

			entry := []toolversions.ToolVersions{{Name: plugin.Name, Versions: []string{formattedVersion}}}
			desired[shimName] = toolversions.Unique(append(entry, desired[shimName]...))
		}
	}

	return nil
}

func applyAllShimsLocked(conf config.Config, desired map[string][]toolversions.ToolVersions, pruneStale bool) error {
	shimDir := Directory(conf)
	if len(desired) > 0 {
		if err := ensureShimDirExists(conf); err != nil {
			return err
		}
	}

	for shimName, versions := range desired {
		finalVersions := versions
		if !pruneStale {
			shimPath := filepath.Join(shimDir, shimName)
			if _, err := os.Stat(shimPath); err == nil {
				oldVersions, err := GetToolsAndVersionsFromShimFile(shimPath)
				if err != nil {
					return err
				}
				finalVersions = toolversions.Unique(append(slices.Clone(versions), oldVersions...))
			}
		}

		if err := writeShimIfChanged(shimDir, shimName, []byte(encode(shimName, finalVersions))); err != nil {
			return err
		}
	}

	entries, err := os.ReadDir(shimDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}

	for _, entry := range entries {
		name := entry.Name()
		if pruneStale {
			if _, keep := desired[name]; !keep {
				if err := os.RemoveAll(filepath.Join(shimDir, name)); err != nil && !os.IsNotExist(err) {
					return err
				}
			}
			continue
		}

		if strings.HasPrefix(name, shimTempPrefix) || reservedShimNames[name] {
			if err := os.Remove(filepath.Join(shimDir, name)); err != nil && !os.IsNotExist(err) {
				return err
			}
		}
	}

	return nil
}

func applyPluginShimsLocked(conf config.Config, plugin plugins.Plugin, desiredForPlugin map[string][]toolversions.ToolVersions) error {
	shimDir := Directory(conf)
	handled := make(map[string]bool, len(desiredForPlugin))

	entries, err := os.ReadDir(shimDir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}

	for _, entry := range entries {
		name := entry.Name()
		shimPath := filepath.Join(shimDir, name)

		if strings.HasPrefix(name, shimTempPrefix) || reservedShimNames[name] {
			if err := os.Remove(shimPath); err != nil && !os.IsNotExist(err) {
				return err
			}
			continue
		}

		if entry.IsDir() {
			continue
		}
		if entry.Type()&fs.ModeSymlink != 0 {
			if info, statErr := os.Stat(shimPath); statErr == nil && info.IsDir() {
				continue
			}
		}

		existingVersions, err := GetToolsAndVersionsFromShimFile(shimPath)
		if err != nil {
			if errors.Is(err, unix.EISDIR) {
				continue
			}
			if !errors.Is(err, os.ErrNotExist) {
				return err
			}
			existingVersions = nil
		}

		hadPlugin := false
		var otherVersions []toolversions.ToolVersions
		for _, tv := range existingVersions {
			if tv.Name == plugin.Name {
				hadPlugin = true
				continue
			}
			otherVersions = append(otherVersions, tv)
		}

		pluginVersions, inDesired := desiredForPlugin[name]
		if !hadPlugin && !inDesired {
			continue
		}

		handled[name] = true
		finalVersions := toolversions.Unique(append(slices.Clone(pluginVersions), otherVersions...))
		if len(finalVersions) == 0 {
			if err := os.Remove(shimPath); err != nil && !os.IsNotExist(err) {
				return err
			}
			continue
		}

		if err := writeShimIfChanged(shimDir, name, []byte(encode(name, finalVersions))); err != nil {
			return err
		}
	}

	if len(desiredForPlugin) > 0 {
		if err := ensureShimDirExists(conf); err != nil {
			return err
		}
	}

	for shimName, versions := range desiredForPlugin {
		if handled[shimName] {
			continue
		}
		if err := writeShimIfChanged(shimDir, shimName, []byte(encode(shimName, versions))); err != nil {
			return err
		}
	}

	return nil
}

func acquireShimLock(conf config.Config) (func(), error) {
	if err := os.MkdirAll(conf.DataDir, 0o777); err != nil {
		return nil, err
	}

	lockPath := filepath.Join(conf.DataDir, shimLockFileName)
	lockFile, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o666)
	if err != nil {
		return nil, err
	}

	for {
		err = unix.Flock(int(lockFile.Fd()), unix.LOCK_EX)
		if !errors.Is(err, unix.EINTR) {
			break
		}
	}
	if err != nil {
		_ = lockFile.Close()
		return nil, err
	}

	return func() {
		_ = unix.Flock(int(lockFile.Fd()), unix.LOCK_UN)
		_ = lockFile.Close()
	}, nil
}

func writeShimIfChanged(shimDir, shimName string, content []byte) error {
	shimPath := filepath.Join(shimDir, shimName)
	if info, err := os.Lstat(shimPath); err == nil && info.Mode().IsRegular() {
		if existing, err := os.ReadFile(shimPath); err == nil {
			if bytes.Equal(existing, content) && unix.Access(shimPath, unix.X_OK) == nil {
				return nil
			}
		}
	}

	return writeShimFileAtomic(shimDir, shimName, content)
}

func createTempShimFile(shimDir string) (*os.File, error) {
	var randBytes [8]byte
	for range 100 {
		if _, err := rand.Read(randBytes[:]); err != nil {
			return nil, err
		}
		tmpPath := filepath.Join(shimDir, shimTempPrefix+hex.EncodeToString(randBytes[:]))
		f, err := os.OpenFile(tmpPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o777)
		if err == nil {
			return f, nil
		}
		if !errors.Is(err, os.ErrExist) {
			return nil, err
		}
	}
	return nil, fmt.Errorf("unable to create temporary shim file in %s", shimDir)
}

func writeShimFileAtomic(shimDir, shimName string, content []byte) error {
	tmpFile, err := createTempShimFile(shimDir)
	if err != nil {
		return err
	}

	tmpPath := tmpFile.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmpFile.Write(content); err != nil {
		_ = tmpFile.Close()
		return err
	}

	if err := tmpFile.Close(); err != nil {
		return err
	}

	if err := os.Rename(tmpPath, filepath.Join(shimDir, shimName)); err != nil {
		return err
	}

	cleanup = false
	return nil
}

// Path returns the path for a shim script
func Path(conf config.Config, shimName string) string {
	return filepath.Join(conf.DataDir, shimDirName, shimName)
}

// Directory returns the path to the shims directory for the current
// configuration.
func Directory(conf config.Config) string {
	return filepath.Join(conf.DataDir, shimDirName)
}

func ensureShimDirExists(conf config.Config) error {
	return os.MkdirAll(filepath.Join(conf.DataDir, shimDirName), 0o777)
}

// ToolExecutables returns a slice of executables for a given tool version
func ToolExecutables(conf config.Config, plugin plugins.Plugin, version toolversions.Version) (executables []string, err error) {
	paths, err := ExecutablePaths(conf, plugin, version)
	if err != nil {
		return []string{}, err
	}

	for _, path := range paths {
		entries, err := os.ReadDir(path)
		if _, ok := err.(*os.PathError); err != nil && !ok {
			return executables, err
		}

		for _, entry := range entries {
			// If entry is dir or cannot be executed by the current user ignore it
			filePath := filepath.Join(path, entry.Name())
			if entry.IsDir() || unix.Access(filePath, unix.X_OK) != nil {
				continue
			}

			executables = append(executables, filePath)
		}
	}
	return executables, err
}

// ExecutablePaths returns a slice of absolute directory paths that tool
// executables are contained in.
func ExecutablePaths(conf config.Config, plugin plugins.Plugin, version toolversions.Version) (paths []string, err error) {
	dirs, err := ExecutableDirs(conf, plugin, version)
	if err != nil {
		return []string{}, err
	}

	shimsDir, err := os.Stat(path.Join(plugin.Dir, "shims"))
	if err == nil && shimsDir.IsDir() {
		paths = append(paths, path.Join(plugin.Dir, "shims"))
	}

	installPath := installs.InstallPath(conf, plugin, version)
	return append(paths, dirsToPaths(dirs, installPath)...), nil
}

// ExecutableDirs returns a slice of relative directory names that tool executables are
// contained in, *inside installs*
func ExecutableDirs(conf config.Config, plugin plugins.Plugin, version toolversions.Version) ([]string, error) {
	var stdOut strings.Builder
	var stdErr strings.Builder

	env := map[string]string{
		"ASDF_INSTALL_TYPE":    version.Type,
		"ASDF_INSTALL_VERSION": version.Value,
		"ASDF_INSTALL_PATH":    installs.InstallPath(conf, plugin, version),
	}

	err := plugin.RunCallback("list-bin-paths", []string{}, env, &stdOut, &stdErr)
	if err != nil {
		if _, ok := err.(plugins.NoCallbackError); ok {
			// assume all executables are located in /bin directory
			return []string{"bin"}, nil
		}

		return []string{}, err
	}

	// use output from list-bin-paths to determine locations for executables
	rawDirs := strings.Split(stdOut.String(), " ")
	var dirs []string

	for _, dir := range rawDirs {
		dirs = append(dirs, strings.TrimSpace(dir))
	}

	return dirs, nil
}

func parse(contents string) (versions []toolversions.ToolVersions) {
	lines := strings.Split(contents, "\n")

	for _, line := range lines {
		if strings.HasPrefix(line, "# asdf-plugin:") {
			segments := strings.Split(line, " ")
			// if doesn't have expected number of elements on line skip
			if len(segments) >= 4 {
				versions = append(versions, toolversions.ToolVersions{Name: segments[2], Versions: []string{segments[3]}})
			}
		}
	}
	return versions
}

func encode(shimName string, toolVersions []toolversions.ToolVersions) string {
	var content string

	content = "#!/usr/bin/env bash\n"

	// Add all asdf-plugin comments
	for _, tool := range toolVersions {
		for _, version := range tool.Versions {
			content += fmt.Sprintf("# asdf-plugin: %s %s\n", tool.Name, version)
		}
	}

	// Add call asdf exec to actually run real command
	content += fmt.Sprintf("exec asdf exec \"%s\" \"$@\"", shimName)

	return content
}

func dirsToPaths(dirs []string, root string) (paths []string) {
	for _, dir := range dirs {
		paths = append(paths, filepath.Join(root, dir))
	}

	return paths
}
