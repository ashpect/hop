package client

import "syscall"

// bornOf is the moment a file was made, which macOS keeps through a rename.
func bornOf(_ string, st *syscall.Stat_t) int64 { return st.Birthtimespec.Nano() }
