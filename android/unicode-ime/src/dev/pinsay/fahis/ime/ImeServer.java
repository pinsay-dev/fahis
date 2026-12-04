package dev.pinsay.fahis.ime;

import android.net.LocalServerSocket;
import android.net.LocalSocket;
import android.system.ErrnoException;
import android.system.Os;
import android.system.OsConstants;

import java.io.IOException;
import java.util.ArrayList;
import java.util.HashSet;
import java.util.List;
import java.util.Set;

/** Accepts connections on the abstract socket fahis_ime_v1_<userId>; each runs as a Channel on its own thread. */
final class ImeServer implements Runnable {
    static final int MAX_CHANNELS = 4;

    private final LocalServerSocket server;
    private final TokenStore store;
    private final Channel.Editor editor;
    private final Set<Channel> live = new HashSet<>();
    private volatile boolean stopped;

    ImeServer(String name, TokenStore store, Channel.Editor editor) throws IOException {
        this.server = new LocalServerSocket(name); // abstract namespace
        this.store = store;
        this.editor = editor;
    }

    @Override
    public void run() {
        while (!stopped) {
            final LocalSocket s;
            try {
                s = server.accept();
            } catch (IOException e) {
                if (stopped) {
                    return;
                }
                try {
                    Thread.sleep(100); // e.g. EMFILE: do not spin
                } catch (InterruptedException ie) {
                    return;
                }
                continue;
            }
            final Channel ch = new Channel(new SocketTransport(s), store, editor);
            synchronized (live) {
                if (stopped || live.size() >= MAX_CHANNELS) {
                    ch.close();
                    continue;
                }
                live.add(ch);
            }
            Thread t = new Thread(() -> {
                try {
                    ch.run();
                } finally {
                    synchronized (live) {
                        live.remove(ch);
                    }
                }
            }, "fahis-ime-channel");
            t.start();
        }
    }

    void stop() {
        stopped = true;
        try {
            Os.shutdown(server.getFileDescriptor(), OsConstants.SHUT_RDWR); // unblocks accept()
        } catch (ErrnoException | RuntimeException e) {
            // best effort
        }
        try {
            server.close();
        } catch (IOException e) {
            // best effort
        }
        List<Channel> copy;
        synchronized (live) {
            copy = new ArrayList<>(live);
        }
        for (Channel ch : copy) {
            ch.close();
        }
    }
}
