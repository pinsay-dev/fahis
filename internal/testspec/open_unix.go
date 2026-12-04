//go:build unix

package testspec

import "syscall"

// openNonBlock keeps opening a FIFO swapped in after the regular-file check from waiting for a writer.
const openNonBlock = syscall.O_NONBLOCK
