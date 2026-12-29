//go:build unix

package shims

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/asdf-vm/asdf/internal/config"
	"golang.org/x/sys/unix"
)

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

func isExecutable(filePath string) bool {
	return unix.Access(filePath, unix.X_OK) == nil
}
