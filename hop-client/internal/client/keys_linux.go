package client

import (
	"runtime"
	"syscall"
	"unsafe"
)

// sysStatx is statx(2)'s number, which the standard library has for neither
// machine. 0 on any other: a file is then known by its name only.
var sysStatx = map[string]uintptr{"amd64": 332, "arm64": 291}[runtime.GOARCH]

// statxBuf is struct statx (256 bytes), with only what is read here named.
type statxBuf struct {
	Mask     uint32
	_        [76]byte
	BornSec  int64 // stx_btime, at byte 80
	BornNsec uint32
	_        [164]byte
}

// bornOf is the moment a file was made, which Linux keeps through a rename
// and tells only through statx. 0 when the disk does not keep it.
func bornOf(path string, _ *syscall.Stat_t) int64 {
	const btime, noFollow = 0x800, 0x100 // STATX_BTIME, AT_SYMLINK_NOFOLLOW
	p, err := syscall.BytePtrFromString(path)
	if err != nil || sysStatx == 0 {
		return 0
	}
	var b statxBuf
	cwd := -100 // AT_FDCWD
	if _, _, e := syscall.Syscall6(sysStatx, uintptr(cwd), uintptr(unsafe.Pointer(p)), noFollow,
		btime, uintptr(unsafe.Pointer(&b)), 0); e != 0 || b.Mask&btime == 0 {
		return 0
	}
	return b.BornSec*1e9 + int64(b.BornNsec)
}
