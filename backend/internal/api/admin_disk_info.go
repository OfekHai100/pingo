package api

import (
	"pinger/backend/internal/resource"
)

// diskInfo reports free/total space for the volume a given path lives on.
// Shared by admin handlers that surface disk usage (e.g. docker volumes).
type diskInfo struct {
	FreeBytes  int64 `json:"free_bytes"`
	TotalBytes int64 `json:"total_bytes"`
}

func sensePathDisk(path string) diskInfo {
	if path == "" {
		return diskInfo{}
	}
	h, _ := resource.SenseHost(path)
	return diskInfo{FreeBytes: h.FreeDiskBytes, TotalBytes: h.TotalDiskBytes}
}
