//go:build unix

package action

import "syscall"

// openNonBlock keeps opening a FIFO named like a media file from waiting for a writer.
const openNonBlock = syscall.O_NONBLOCK
