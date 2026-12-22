//go:build unix

package studio

import "syscall"

// A file can be replaced by a FIFO between Lstat and OpenFile.
const nonblockingOpen = syscall.O_NONBLOCK
