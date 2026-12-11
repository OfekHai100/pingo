//go:build linux

package main

import (
	"fmt"

	"golang.org/x/sys/unix"
)

// statfsBytes returns (total, free) bytes on the filesystem containing path,
// via statfs(2). free is Bavail (space available to unprivileged users),
// matching Kubernetes' own disk-pressure accounting.
func statfsBytes(path string) (total int64, free int64, err error) {
	var stat unix.Statfs_t
	if err := unix.Statfs(path, &stat); err != nil {
		return 0, 0, fmt.Errorf("statfs(%q): %w", path, err)
	}
	blockSize := int64(stat.Bsize) //nolint:unconvert // Bsize's width varies by platform within linux/*
	return blockSize * int64(stat.Blocks), blockSize * int64(stat.Bavail), nil
}
