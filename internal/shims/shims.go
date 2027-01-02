// Package shims manages writing and parsing of asdf shim scripts.
package shims

import (
	"bufio"
	"errors"
	"fmt"
	"io"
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
)

const (
	shimDirName      = "shims"
	shimLockFileName = "shims.lock"
	shimTempPrefix   = ".asdf-shim-"
	shimHeaderPrefix = "# asdf-plugin:"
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

type pluginVersion struct {
	plugin  plugins.Plugin
	version toolversions.Version
}

func listPluginVersions(conf config.Config) ([]pluginVersion, error) {
	pluginList, err := plugins.List(conf, false, false)
	if err != nil {
		return nil, err
	}

	var result []pluginVersion
	for _, plugin := range pluginList {
		installedVersions, err := installs.Installed(conf, plugin)
		if err != nil {
			return nil, err
		}
		for _, version := range installedVersions {
			result = append(result, pluginVersion{
				plugin:  plugin,
				version: toolversions.Parse(version),
			})
		}
	}
	return result, nil
}

func runReshimHooks(conf config.Config, prefix string, targets []pluginVersion, stdOut, stdErr io.Writer) error {
	for _, target := range targets {
		err := hook.RunWithOutput(
			conf,
			fmt.Sprintf("%s_asdf_reshim_%s", prefix, target.plugin.Name),
			[]string{toolversions.Format(target.version)},
			stdOut,
			stdErr,
		)
		if err != nil {
			return err
		}
	}
	return nil
}

// Regenerate atomically rebuilds all shim scripts from installed plugin state.
func Regenerate(conf config.Config, stdOut, stdErr io.Writer) error {
	preTargets, err := listPluginVersions(conf)
	if err != nil {
		return err
	}
	if err := runReshimHooks(conf, "pre", preTargets, stdOut, stdErr); err != nil {
		return err
	}

	unlock, err := acquireShimLock(conf)
	if err != nil {
		return err
	}

	targets, err := rebuildAllLocked(conf)
	unlock()
	if err != nil {
		return err
	}

	return runReshimHooks(conf, "post", targets, stdOut, stdErr)
}

func rebuildAllLocked(conf config.Config) ([]pluginVersion, error) {
	targets, err := listPluginVersions(conf)
	if err != nil {
		return nil, err
	}

	desired := make(map[string][]toolversions.ToolVersions)
	// Iterate in reverse so newer versions appear first in generated shims,
	// matching the previous prepend behavior.
	for i := len(targets) - 1; i >= 0; i-- {
		target := targets[i]
		executables, err := ToolExecutables(conf, target.plugin, target.version)
		if err != nil {
			return nil, err
		}
		formatted := toolversions.Format(target.version)
		for _, executablePath := range executables {
			shimName := filepath.Base(executablePath)
			if reservedShimNames[shimName] {
				continue
			}
			desired[shimName] = append(desired[shimName], toolversions.ToolVersions{
				Name:     target.plugin.Name,
				Versions: []string{formatted},
			})
		}
	}

	shimDir := Directory(conf)
	if len(desired) > 0 {
		if err := ensureShimDirExists(conf); err != nil {
			return nil, err
		}
	}

	for shimName, versions := range desired {
		content := encode(shimName, toolversions.Unique(versions))
		if err := writeShimFileAtomic(shimDir, shimName, []byte(content)); err != nil {
			return nil, err
		}
	}

	if err := removeStaleShims(shimDir, desired); err != nil {
		return nil, err
	}

	return targets, nil
}

func removeStaleShims(shimDir string, desired map[string][]toolversions.ToolVersions) error {
	entries, err := os.ReadDir(shimDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}

	for _, entry := range entries {
		name := entry.Name()
		if _, keep := desired[name]; keep || entry.IsDir() {
			continue
		}
		filePath := filepath.Join(shimDir, name)
		isTempOrReserved := strings.HasPrefix(name, shimTempPrefix) || reservedShimNames[name]
		if isTempOrReserved || (entry.Type().IsRegular() && hasShimHeader(filePath)) {
			if err := os.Remove(filePath); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
	}

	return nil
}

func hasShimHeader(filePath string) bool {
	f, err := os.Open(filePath)
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()

	scanner := bufio.NewScanner(io.LimitReader(f, 4096))
	for scanner.Scan() {
		if strings.HasPrefix(scanner.Text(), shimHeaderPrefix) {
			return true
		}
	}
	return false
}

func removeReservedShim(conf config.Config, shimName string) error {
	if err := os.Remove(Path(conf, shimName)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// GenerateForVersion loops over all the executable files found for a tool and
// merges them into existing shims atomically under the shim lock.
func GenerateForVersion(conf config.Config, plugin plugins.Plugin, version toolversions.Version, stdOut io.Writer, stdErr io.Writer) error {
	target := []pluginVersion{{plugin: plugin, version: version}}
	if err := runReshimHooks(conf, "pre", target, stdOut, stdErr); err != nil {
		return err
	}

	unlock, err := acquireShimLock(conf)
	if err != nil {
		return err
	}

	err = generateForVersionLocked(conf, plugin, version)
	unlock()
	if err != nil {
		return err
	}

	return runReshimHooks(conf, "post", target, stdOut, stdErr)
}

func generateForVersionLocked(conf config.Config, plugin plugins.Plugin, version toolversions.Version) error {
	executables, err := ToolExecutables(conf, plugin, version)
	if err != nil {
		return err
	}

	shimDir := Directory(conf)
	formatted := toolversions.Format(version)
	for _, executablePath := range executables {
		shimName := filepath.Base(executablePath)
		shimPath := Path(conf, shimName)
		if reservedShimNames[shimName] {
			if err := removeReservedShim(conf, shimName); err != nil {
				return err
			}
			continue
		}

		if err := ensureShimDirExists(conf); err != nil {
			return err
		}

		versions := []toolversions.ToolVersions{{Name: plugin.Name, Versions: []string{formatted}}}
		oldVersions, err := GetToolsAndVersionsFromShimFile(shimPath)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if err == nil {
			versions = toolversions.Unique(append(versions, oldVersions...))
		}

		if err := writeShimFileAtomic(shimDir, shimName, []byte(encode(shimName, versions))); err != nil {
			return err
		}
	}

	return nil
}

// Write generates a shim script for a single plugin version and writes it
// atomically to disk.
func Write(conf config.Config, plugin plugins.Plugin, version toolversions.Version, executablePath string) error {
	unlock, err := acquireShimLock(conf)
	if err != nil {
		return err
	}
	defer unlock()

	shimName := filepath.Base(executablePath)
	if reservedShimNames[shimName] {
		// Remove any stale shim left over from before this guard existed.
		return removeReservedShim(conf, shimName)
	}

	if err := ensureShimDirExists(conf); err != nil {
		return err
	}

	versions := []toolversions.ToolVersions{{Name: plugin.Name, Versions: []string{toolversions.Format(version)}}}
	return writeShimFileAtomic(Directory(conf), shimName, []byte(encode(shimName, versions)))
}

func writeShimFileAtomic(shimDir, shimName string, content []byte) error {
	tmpFile, err := os.CreateTemp(shimDir, shimTempPrefix+"*")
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

	if err := tmpFile.Chmod(0o755); err != nil {
		_ = tmpFile.Close()
		return err
	}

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
			if entry.IsDir() || !isExecutable(filePath) {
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
		if strings.HasPrefix(line, shimHeaderPrefix) {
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
