package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestStandaloneStartup(t *testing.T) {
	root := t.TempDir()
	cli := filepath.Join(root, "asdf")
	if err := os.WriteFile(cli, []byte("#!/bin/sh\n[ \"$1\" = version ] || exit 1\nprintf '0.20.2-test\\n'\n"), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ASDF_CONFIG_FILE", filepath.Join(root, "asdfrc"))
	t.Setenv("ASDF_DATA_DIR", filepath.Join(root, "data"))
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	stdout := startupOutput{cancel: cancel}
	var stderr bytes.Buffer
	if err := run(ctx, []string{"--asdf", cli, "--dir", root, "--port", "0"}, &stdout, &stderr); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stdout.String(), "asdf UI: http://127.0.0.1:") || !strings.Contains(stdout.String(), root) {
		t.Fatalf("missing startup output: %s", stdout.String())
	}
}

func TestEntryValidation(t *testing.T) {
	for _, args := range [][]string{{"--help"}, {"extra"}, {"--asdf", "/missing/asdf"}} {
		var out bytes.Buffer
		err := run(context.Background(), args, &out, &out)
		if args[0] == "--help" {
			if err != nil {
				t.Fatal(err)
			}
		} else if err == nil {
			t.Fatalf("accepted %v", args)
		}
	}
}

// Cancel only after the service has printed its startup address.
type startupOutput struct {
	bytes.Buffer
	cancel context.CancelFunc
}

func (w *startupOutput) Write(p []byte) (int, error) {
	n, err := w.Buffer.Write(p)
	w.cancel()
	return n, err
}
