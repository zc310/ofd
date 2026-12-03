//go:build (linux && !android) || darwin || windows

package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

type historyEntry struct {
	Paths [2]string `json:"paths"`
	Time  time.Time `json:"time"`
}

// 使用锁和原子替换，避免多个窗口同时更新时丢失记录。
func withHistory(update func([]historyEntry) ([]historyEntry, error), write bool) ([]historyEntry, error) {
	dir, err := historyDir()
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	lock, err := os.OpenFile(filepath.Join(dir, "history.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	defer func() { _ = lock.Close() }()
	if err := lockHistory(lock); err != nil {
		return nil, err
	}
	defer func() { _ = unlockHistory(lock) }()
	path := filepath.Join(dir, "history.json")
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	var entries []historyEntry
	if err == nil {
		if err := json.Unmarshal(data, &entries); err != nil {
			return nil, fmt.Errorf("%s: %w", tr("readHistory"), err)
		}
	}
	entries, err = update(entries)
	if err != nil || !write {
		return entries, err
	}
	data, err = json.MarshalIndent(entries, "", "  ")
	if err != nil {
		return nil, err
	}
	f, err := os.CreateTemp(dir, ".history-*.json")
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close(); _ = os.Remove(f.Name()) }()
	if _, err := f.Write(data); err != nil {
		return nil, err
	}
	if err := f.Close(); err != nil {
		return nil, err
	}
	if err := os.Rename(f.Name(), path); err != nil {
		return nil, err
	}
	return entries, nil
}

func loadHistory() ([]historyEntry, error) {
	return withHistory(func(entries []historyEntry) ([]historyEntry, error) { return entries, nil }, false)
}

func recordHistory(paths [2]string, at time.Time) error {
	_, err := withHistory(func(entries []historyEntry) ([]historyEntry, error) {
		result := []historyEntry{{Paths: paths, Time: at}}
		for _, entry := range entries {
			if entry.Paths != paths {
				result = append(result, entry)
			}
		}
		return result, nil
	}, true)
	return err
}

func removeHistory(paths [2]string) ([]historyEntry, error) {
	return withHistory(func(entries []historyEntry) ([]historyEntry, error) {
		result := make([]historyEntry, 0, len(entries))
		for _, entry := range entries {
			if entry.Paths != paths {
				result = append(result, entry)
			}
		}
		return result, nil
	}, true)
}
