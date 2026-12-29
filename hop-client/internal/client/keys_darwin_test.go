package client

import "syscall"

// madeUpStat is an empty file on a FAT disk, as macOS shows it.
func madeUpStat() *syscall.Stat_t {
	return &syscall.Stat_t{Ino: 1<<64 - 8, Birthtimespec: syscall.Timespec{Sec: 1797993888}}
}
