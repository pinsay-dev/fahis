package dev.pinsay.fahis.ime;

import java.io.IOException;
import java.util.Arrays;

/** Reads a provisioned token: exactly TOKEN_BYTES bytes followed by end of stream, all before a deadline. */
final class TokenReader {
    static final long DEADLINE_MS = 2_000;

    /** A byte source whose reads fail with IOException once the deadline passes. Returns -1 at end of stream. */
    interface Source {
        int read(byte[] buf, int off, int len, long deadlineNanos) throws IOException;
    }

    private TokenReader() {}

    /** Returns the token, or throws when the stream is short, long, or late. Partial data is wiped. */
    static byte[] read(Source src, long deadlineNanos) throws IOException {
        byte[] buf = new byte[Wire.TOKEN_BYTES];
        boolean ok = false;
        try {
            int off = 0;
            while (off < buf.length) {
                int r = src.read(buf, off, buf.length - off, deadlineNanos);
                if (r < 0) {
                    throw new IOException("token too short");
                }
                off += r;
            }
            byte[] extra = new byte[1];
            int r;
            do {
                r = src.read(extra, 0, 1, deadlineNanos);
            } while (r == 0);
            if (r != -1) {
                throw new IOException("token too long");
            }
            ok = true;
            return buf;
        } finally {
            if (!ok) {
                Arrays.fill(buf, (byte) 0);
            }
        }
    }
}
