package dev.pinsay.fahis.ime;

import java.io.Closeable;
import java.io.IOException;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.List;

/**
 * The in-memory session token (SPEC 13.3). Never logged or written to disk.
 *
 * <ul>
 *   <li>A token authenticates exactly one channel and is then wiped (single use).</li>
 *   <li>Provisioning a new token (rotation) wipes the old one and closes every authenticated channel.</li>
 *   <li>A token not used within TOKEN_TTL_MS of provisioning expires.</li>
 *   <li>Authentication waits briefly for a provisioning still being read, so the host may connect as soon as
 *       its content write returns.</li>
 * </ul>
 */
final class TokenStore {
    static final long TOKEN_TTL_MS = 60_000;
    static final long PENDING_WAIT_MS = 2_500;

    interface Clock {
        long nowMs();
    }

    private final Clock clock;
    private byte[] token;
    private long issuedAtMs;
    private int pending;
    private final List<Closeable> channels = new ArrayList<>();

    TokenStore(Clock clock) {
        this.clock = clock;
    }

    /** Marks a provisioning as started (an accepted openFile whose bytes are still being read). */
    synchronized void beginProvision() {
        pending++;
    }

    /**
     * Ends a provisioning. A non-null token rotates: the previous token is wiped and every authenticated channel
     * closed. The caller's array is copied; the caller wipes its own copy.
     */
    void endProvision(byte[] newToken) {
        List<Closeable> toClose = new ArrayList<>();
        synchronized (this) {
            pending--;
            if (newToken != null && newToken.length == Wire.TOKEN_BYTES) {
                wipe();
                token = Arrays.copyOf(newToken, newToken.length);
                issuedAtMs = clock.nowMs();
                toClose.addAll(channels);
                channels.clear();
            }
            notifyAll();
        }
        closeQuietly(toClose);
    }

    /**
     * Checks a candidate token in constant time. On success the token is consumed and channel registered so a
     * later rotation closes it.
     */
    synchronized boolean authenticate(byte[] candidate, Closeable channel) throws InterruptedException {
        long deadline = System.nanoTime() + PENDING_WAIT_MS * 1_000_000L;
        while (pending > 0) {
            long leftMs = (deadline - System.nanoTime()) / 1_000_000L;
            if (leftMs <= 0) {
                break;
            }
            wait(leftMs);
        }
        if (token == null) {
            return false;
        }
        if (clock.nowMs() - issuedAtMs > TOKEN_TTL_MS) {
            wipe();
            return false;
        }
        if (!Policy.tokenEquals(token, candidate)) {
            return false;
        }
        wipe();
        channels.add(channel);
        return true;
    }

    synchronized void release(Closeable channel) {
        channels.remove(channel);
    }

    /** Wipes the token and closes every authenticated channel (service shutdown). */
    void reset() {
        List<Closeable> toClose;
        synchronized (this) {
            wipe();
            toClose = new ArrayList<>(channels);
            channels.clear();
        }
        closeQuietly(toClose);
    }

    synchronized boolean hasToken() {
        return token != null;
    }

    private void wipe() {
        if (token != null) {
            Arrays.fill(token, (byte) 0);
            token = null;
        }
    }

    private static void closeQuietly(List<Closeable> list) {
        for (Closeable c : list) {
            try {
                c.close();
            } catch (IOException e) {
                // closing is best effort
            }
        }
    }
}
