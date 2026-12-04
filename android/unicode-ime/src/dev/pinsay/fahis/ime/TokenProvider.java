package dev.pinsay.fahis.ime;

import android.content.ContentProvider;
import android.content.ContentValues;
import android.database.Cursor;
import android.net.Uri;
import android.os.Binder;
import android.os.Bundle;
import android.os.CancellationSignal;
import android.os.ParcelFileDescriptor;

import java.io.FileNotFoundException;
import java.io.IOException;
import java.util.Arrays;

/**
 * Token provisioning (SPEC 13.3). The only accepted operation is openFile(content://dev.pinsay.fahis.ime.session/token,
 * "w") from Binder caller UID 2000 (shell) or 0 (root). It returns the write end of an in-memory pipe; exactly 32
 * bytes followed by end of stream within 2 s become the new token. Nothing is logged or written to disk.
 */
public final class TokenProvider extends ContentProvider {
    static final String AUTHORITY = "dev.pinsay.fahis.ime.session";
    static final String TOKEN_PATH = "/token";

    @Override
    public boolean onCreate() {
        return true;
    }

    @Override
    public ParcelFileDescriptor openFile(Uri uri, String mode) throws FileNotFoundException {
        // Binder identity is the caller's here: ContentProvider.Transport does not clear it before openFile.
        if (!Policy.trustedUid(Binder.getCallingUid())) {
            throw new SecurityException("caller not allowed");
        }
        if (!"w".equals(mode) || !AUTHORITY.equals(uri.getAuthority()) || !TOKEN_PATH.equals(uri.getPath())
                || uri.getQuery() != null || uri.getFragment() != null) {
            throw new SecurityException("unsupported operation");
        }
        final ParcelFileDescriptor[] pipe;
        try {
            pipe = ParcelFileDescriptor.createPipe();
        } catch (IOException e) {
            throw new FileNotFoundException("pipe unavailable");
        }
        final long deadline = System.nanoTime() + TokenReader.DEADLINE_MS * 1_000_000L;
        Session.TOKENS.beginProvision();
        Thread reader = new Thread(() -> {
            byte[] token = null;
            try {
                token = TokenReader.read(new FdSource(pipe[0].getFileDescriptor()), deadline);
            } catch (IOException e) {
                token = null;
            } finally {
                Session.TOKENS.endProvision(token);
                if (token != null) {
                    Arrays.fill(token, (byte) 0);
                }
                try {
                    pipe[0].close();
                } catch (IOException e) {
                    // best effort
                }
            }
        }, "fahis-ime-token");
        reader.start();
        return pipe[1];
    }

    @Override
    public ParcelFileDescriptor openFile(Uri uri, String mode, CancellationSignal signal)
            throws FileNotFoundException {
        return openFile(uri, mode);
    }

    @Override
    public Cursor query(Uri uri, String[] projection, String selection, String[] selectionArgs, String sortOrder) {
        throw new SecurityException("unsupported operation");
    }

    @Override
    public String getType(Uri uri) {
        return null;
    }

    @Override
    public Uri insert(Uri uri, ContentValues values) {
        throw new SecurityException("unsupported operation");
    }

    @Override
    public int delete(Uri uri, String selection, String[] selectionArgs) {
        throw new SecurityException("unsupported operation");
    }

    @Override
    public int update(Uri uri, ContentValues values, String selection, String[] selectionArgs) {
        throw new SecurityException("unsupported operation");
    }

    @Override
    public Bundle call(String method, String arg, Bundle extras) {
        throw new SecurityException("unsupported operation");
    }
}
