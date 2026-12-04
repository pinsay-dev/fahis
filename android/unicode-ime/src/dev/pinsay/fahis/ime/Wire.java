package dev.pinsay.fahis.ime;

import java.io.EOFException;
import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;

/** Protocol 1 framing (SPEC 13.3): a four-byte big-endian length, then a JSON UTF-8 payload. */
final class Wire {
    static final int PROTOCOL = 1;
    static final int MAX_FRAME = 128 * 1024;
    static final int MAX_TEXT_BYTES = 64 * 1024;
    static final int TOKEN_BYTES = 32;

    private Wire() {}

    /**
     * Reads one frame. Returns null on a clean end of stream before the first header byte. A length of zero or
     * above MAX_FRAME, or a stream that ends inside a frame, is an IOException.
     */
    static byte[] readFrame(InputStream in) throws IOException {
        int b0 = in.read();
        if (b0 < 0) {
            return null;
        }
        byte[] rest = new byte[3];
        readFully(in, rest);
        long len = ((long) b0 << 24) | ((rest[0] & 0xffL) << 16) | ((rest[1] & 0xffL) << 8) | (rest[2] & 0xffL);
        if (len <= 0 || len > MAX_FRAME) {
            throw new IOException("frame length out of range");
        }
        byte[] payload = new byte[(int) len];
        readFully(in, payload);
        return payload;
    }

    static void writeFrame(OutputStream out, byte[] payload) throws IOException {
        if (payload.length <= 0 || payload.length > MAX_FRAME) {
            throw new IOException("frame length out of range");
        }
        int n = payload.length;
        byte[] frame = new byte[4 + n];
        frame[0] = (byte) (n >>> 24);
        frame[1] = (byte) (n >>> 16);
        frame[2] = (byte) (n >>> 8);
        frame[3] = (byte) n;
        System.arraycopy(payload, 0, frame, 4, n);
        out.write(frame);
        out.flush();
    }

    static void readFully(InputStream in, byte[] buf) throws IOException {
        int off = 0;
        while (off < buf.length) {
            int r = in.read(buf, off, buf.length - off);
            if (r < 0) {
                throw new EOFException("stream ended inside a frame");
            }
            off += r;
        }
    }
}
