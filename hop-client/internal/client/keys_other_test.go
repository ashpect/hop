//go:build !darwin

package client

import "syscall"

// madeUpStat is an empty file on a FAT disk.
func madeUpStat() *syscall.Stat_t { return &syscall.Stat_t{Ino: 1<<64 - 8} }
