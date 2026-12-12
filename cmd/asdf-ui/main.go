// asdf-ui is an optional local browser companion for asdf.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/asdf-vm/asdf/internal/webui"
)

func main() {
	if err := run(context.Background(), os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("asdf-ui", flag.ContinueOnError)
	flags.SetOutput(stderr)
	port := flags.Int("port", 9630, "Local HTTP port (0 selects an available port)")
	dir := flags.String("dir", ".", "Project directory to manage")
	executable := flags.String("asdf", "asdf", "Path to the asdf CLI executable")
	if err := flags.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return nil
		}
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected arguments: %s", strings.Join(flags.Args(), " "))
	}
	path, err := exec.LookPath(*executable)
	if err != nil {
		return fmt.Errorf("cannot find asdf; use --asdf /path/to/asdf: %w", err)
	}
	path, err = filepath.Abs(path)
	if err != nil {
		return err
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	selfInfo, err := os.Stat(self)
	if err != nil {
		return err
	}
	targetInfo, err := os.Stat(path)
	if err != nil {
		return err
	}
	if os.SameFile(selfInfo, targetInfo) {
		return fmt.Errorf("--asdf must point to the asdf CLI, not asdf-ui")
	}
	versionCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	command := exec.CommandContext(versionCtx, path, "version")
	command.WaitDelay = time.Second
	output, err := command.Output()
	if err != nil {
		return fmt.Errorf("cannot run asdf version: %w", err)
	}
	return webui.Serve(ctx, *port, *dir, strings.TrimSpace(string(output)), path, stdout)
}
