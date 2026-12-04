package dev.pinsay.fahis.ime;

import java.io.Closeable;
import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;
import java.util.Arrays;

/**
 * One accepted connection (SPEC 13.3): peer-credential check, then one authentication frame, then commands. Any
 * protocol violation ends the connection. Free of android.* so the policy is tested on a desktop JVM.
 */
final class Channel implements Runnable, Closeable {
    static final int AUTH_TIMEOUT_MS = 5_000;
    static final int IDLE_TIMEOUT_MS = 60_000;

    /** The accepted socket as the channel sees it. */
    interface Transport extends Closeable {
        /** The kernel-supplied UID of the connecting process (SO_PEERCRED). */
        int peerUid() throws IOException;

        InputStream in() throws IOException;

        OutputStream out() throws IOException;

        void setReadTimeoutMs(int ms) throws IOException;
    }

    /** Applies one command on the editor thread and returns a Messages status. */
    interface Editor {
        String apply(boolean replace, String text);
    }

    private final Transport transport;
    private final TokenStore store;
    private final Editor editor;
    private volatile boolean closed;

    Channel(Transport transport, TokenStore store, Editor editor) {
        this.transport = transport;
        this.store = store;
        this.editor = editor;
    }

    @Override
    public void run() {
        try {
            // Kernel-supplied credentials are checked before a single byte is read: app UIDs never reach the
            // token comparison.
            if (!Policy.trustedUid(transport.peerUid())) {
                return;
            }
            InputStream in = transport.in();
            OutputStream out = transport.out();
            transport.setReadTimeoutMs(AUTH_TIMEOUT_MS);
            byte[] first = Wire.readFrame(in);
            if (first == null) {
                return;
            }
            byte[] candidate;
            try {
                candidate = Messages.parseAuth(first);
            } catch (Messages.BadMessage e) {
                Wire.writeFrame(out, Messages.response(Messages.AUTH_ID, Messages.ERROR, 0));
                return;
            } finally {
                Arrays.fill(first, (byte) 0);
            }
            boolean ok;
            try {
                ok = store.authenticate(candidate, this);
            } finally {
                Arrays.fill(candidate, (byte) 0);
            }
            if (!ok) {
                Wire.writeFrame(out, Messages.response(Messages.AUTH_ID, Messages.ERROR, 0));
                return;
            }
            Wire.writeFrame(out, Messages.response(Messages.AUTH_ID, Messages.OK, 0));
            transport.setReadTimeoutMs(IDLE_TIMEOUT_MS);
            while (!closed) {
                byte[] payload = Wire.readFrame(in);
                if (payload == null) {
                    return;
                }
                Messages.Command cmd;
                try {
                    cmd = Messages.parseCommand(payload);
                } catch (Messages.BadMessage e) {
                    Wire.writeFrame(out, Messages.response(Messages.idOrEmpty(payload), Messages.ERROR, 0));
                    return;
                }
                String status;
                try {
                    status = editor.apply(cmd.replace, cmd.text);
                } catch (RuntimeException e) {
                    status = Messages.ERROR;
                }
                int cp = Messages.OK.equals(status) ? cmd.text.codePointCount(0, cmd.text.length()) : 0;
                Wire.writeFrame(out, Messages.response(cmd.id, status, cp));
            }
        } catch (IOException e) {
            // Timeouts, resets and rotation-closed sockets all end the channel.
        } catch (InterruptedException e) {
            Thread.currentThread().interrupt();
        } finally {
            store.release(this);
            closeTransport();
        }
    }

    @Override
    public void close() {
        closed = true;
        closeTransport();
    }

    boolean isClosed() {
        return closed;
    }

    private void closeTransport() {
        closed = true;
        try {
            transport.close();
        } catch (IOException e) {
            // best effort
        }
    }
}
