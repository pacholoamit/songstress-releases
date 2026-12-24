//go:build darwin

package wizard

import (
	"bytes"
	"os"
	"syscall"
	"unsafe"
)

// openPTY opens a new pseudo-terminal, as posix_openpt, grantpt, unlockpt
// and ptsname do: its size is 0 columns by 0 rows until someone sets it.
func openPTY() (master, slave *os.File, err error) {
	fd, err := syscall.Open("/dev/ptmx", syscall.O_RDWR|syscall.O_NOCTTY|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, nil, err
	}
	master = os.NewFile(uintptr(fd), "/dev/ptmx")
	var name [128]byte
	for _, req := range []struct {
		op  uintptr
		arg unsafe.Pointer
	}{{syscall.TIOCPTYGRANT, nil}, {syscall.TIOCPTYUNLK, nil}, {syscall.TIOCPTYGNAME, unsafe.Pointer(&name[0])}} {
		if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, uintptr(fd), req.op, uintptr(req.arg)); e != 0 {
			master.Close()
			return nil, nil, e
		}
	}
	path := string(name[:bytes.IndexByte(name[:], 0)])
	slave, err = os.OpenFile(path, os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		master.Close()
		return nil, nil, err
	}
	return master, slave, nil
}
