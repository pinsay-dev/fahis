package dev.pinsay.fahis.ime;

import android.system.ErrnoException;
import android.system.Os;
import android.system.OsConstants;
import android.system.StructPollfd;

import java.io.FileDescriptor;
import java.io.IOException;

/** A pipe read end with a hard deadline: poll(2) before every read, so a stalled writer cannot hold the reader. */
final class FdSource implements TokenReader.Source {
    private final FileDescriptor fd;

    FdSource(FileDescriptor fd) {
        this.fd = fd;
    }

    @Override
    public int read(byte[] buf, int off, int len, long deadlineNanos) throws IOException {
        while (true) {
            long leftMs = (deadlineNanos - System.nanoTime()) / 1_000_000L;
            if (leftMs <= 0) {
                throw new IOException("token deadline passed");
            }
            StructPollfd p = new StructPollfd();
            p.fd = fd;
            p.events = (short) OsConstants.POLLIN;
            try {
                int n = Os.poll(new StructPollfd[] {p}, (int) Math.min(leftMs, Integer.MAX_VALUE));
                if (n == 0) {
                    continue;
                }
                int r = Os.read(fd, buf, off, len);
                return r == 0 ? -1 : r;
            } catch (ErrnoException e) {
                if (e.errno == OsConstants.EINTR) {
                    continue;
                }
                throw new IOException("token read failed");
            }
        }
    }
}
