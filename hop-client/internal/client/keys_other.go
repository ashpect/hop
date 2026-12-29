//go:build !darwin && !linux

package client

import "syscall"

// bornOf is 0 here: an item is known by its name only, and a renamed one is
// a new resource, with no grants.
func bornOf(string, *syscall.Stat_t) int64 { return 0 }
