package dev.pinsay.fahis.ime;

import android.net.LocalSocket;
import android.system.ErrnoException;
import android.system.Os;
import android.system.OsConstants;

import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;

/** An accepted abstract-namespace socket. The peer UID comes from the kernel (SO_PEERCRED). */
final class SocketTransport implements Channel.Transport {
    private final LocalSocket socket;

    SocketTransport(LocalSocket socket) {
        this.socket = socket;
    }

    @Override
    public int peerUid() throws IOException {
        return socket.getPeerCredentials().getUid();
    }

    @Override
    public InputStream in() throws IOException {
        return socket.getInputStream();
    }

    @Override
    public OutputStream out() throws IOException {
        return socket.getOutputStream();
    }

    @Override
    public void setReadTimeoutMs(int ms) throws IOException {
        socket.setSoTimeout(ms);
    }

    @Override
    public void close() throws IOException {
        // shutdown(2) wakes a thread blocked in read on this socket; close alone may not.
        try {
            Os.shutdown(socket.getFileDescriptor(), OsConstants.SHUT_RDWR);
        } catch (ErrnoException | RuntimeException e) {
            // already closed or never connected
        }
        socket.close();
    }
}
