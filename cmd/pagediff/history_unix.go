//go:build (linux && !android) || darwin

package main

import (
	"os"
	"path/filepath"
	"runtime"
	"syscall"
)

func historyDir() (string, error) {
	if runtime.GOOS == "linux" {
		base := os.Getenv("XDG_DATA_HOME")
		if filepath.IsAbs(base) {
			return filepath.Join(base, "zc310", "pagediff"), nil
		}
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	if runtime.GOOS == "darwin" {
		return filepath.Join(home, "Library", "Application Support", "zc310", "pagediff"), nil
	}
	return filepath.Join(home, ".local", "share", "zc310", "pagediff"), nil
}

func lockHistory(f *os.File) error   { return syscall.Flock(int(f.Fd()), syscall.LOCK_EX) }
func unlockHistory(f *os.File) error { return syscall.Flock(int(f.Fd()), syscall.LOCK_UN) }
