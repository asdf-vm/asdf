//go:build unix

package shims

import (
	"os"

	"golang.org/x/sys/unix"
)

func tryAcquireShimLock(lockPath string) error {
	f, err := os.OpenFile(lockPath, os.O_RDWR, 0o666)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	err = unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB)
	if err == nil {
		_ = unix.Flock(int(f.Fd()), unix.LOCK_UN)
	}
	return err
}
