//go:build windows

package shims

import (
	"os"
	"path/filepath"

	"github.com/asdf-vm/asdf/internal/config"
	"golang.org/x/sys/windows"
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

	var overlapped windows.Overlapped
	err = windows.LockFileEx(
		windows.Handle(lockFile.Fd()),
		windows.LOCKFILE_EXCLUSIVE_LOCK,
		0,
		1,
		0,
		&overlapped,
	)
	if err != nil {
		_ = lockFile.Close()
		return nil, err
	}

	return func() {
		var unlockOverlapped windows.Overlapped
		_ = windows.UnlockFileEx(windows.Handle(lockFile.Fd()), 0, 1, 0, &unlockOverlapped)
		_ = lockFile.Close()
	}, nil
}

func isExecutable(filePath string) bool {
	info, err := os.Stat(filePath)
	return err == nil && info.Mode().IsRegular()
}
