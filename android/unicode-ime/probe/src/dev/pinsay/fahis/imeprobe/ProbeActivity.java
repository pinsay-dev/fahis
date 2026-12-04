package dev.pinsay.fahis.imeprobe;

import android.app.Activity;
import android.net.LocalSocket;
import android.net.LocalSocketAddress;
import android.net.Uri;
import android.os.Bundle;
import android.os.ParcelFileDescriptor;
import android.os.Process;
import android.util.Base64;
import android.util.Log;

import java.io.FileOutputStream;
import java.io.InputStream;
import java.io.OutputStream;
import java.nio.charset.StandardCharsets;
import java.security.SecureRandom;

/**
 * Live-test helper. Started with "am start -n dev.pinsay.fahis.imeprobe/.ProbeActivity --es nonce N", it runs as
 * an ordinary app UID and:
 * 1. writes 32 random bytes to content://dev.pinsay.fahis.ime.session/token (expected: SecurityException);
 * 2. connects to the abstract socket fahis_ime_v1_<user> and sends an auth frame (expected: closed without any
 *    response, which is the peer-credential rejection; a token rejection would answer status "error").
 * It logs one line "N provider=<result> socket=<result>" under tag FahisImeProbe. Its tokens are its own random
 * bytes; it never sees the host's token.
 */
public final class ProbeActivity extends Activity {
    private static final String TAG = "FahisImeProbe";

    @Override
    protected void onCreate(Bundle state) {
        super.onCreate(state);
        String nonce = getIntent().getStringExtra("nonce");
        final String n = nonce != null && nonce.matches("[A-Za-z0-9]{1,32}") ? nonce : "none";
        new Thread(() -> {
            String p = probeProvider();
            String s = probeSocket();
            Log.i(TAG, n + " uid=" + Process.myUid() + " provider=" + p + " socket=" + s);
            runOnUiThread(this::finish);
        }).start();
    }

    private static byte[] random32() {
        byte[] b = new byte[32];
        new SecureRandom().nextBytes(b);
        return b;
    }

    private String probeProvider() {
        Uri uri = Uri.parse("content://dev.pinsay.fahis.ime.session/token");
        try (ParcelFileDescriptor pfd = getContentResolver().openFileDescriptor(uri, "w")) {
            if (pfd == null) {
                return "null";
            }
            try (FileOutputStream out = new FileOutputStream(pfd.getFileDescriptor())) {
                out.write(random32());
            }
            return "accepted";
        } catch (SecurityException e) {
            return "denied";
        } catch (Exception e) {
            return "failed:" + e.getClass().getSimpleName();
        }
    }

    private String probeSocket() {
        String name = "fahis_ime_v1_" + (Process.myUid() / 100000);
        LocalSocket s = new LocalSocket();
        try {
            s.connect(new LocalSocketAddress(name));
        } catch (Exception e) {
            close(s);
            return "connect_failed:" + e.getClass().getSimpleName();
        }
        try {
            s.setSoTimeout(5000);
            byte[] payload = ("{\"v\":1,\"token\":\"" + Base64.encodeToString(random32(), Base64.NO_WRAP) + "\"}")
                    .getBytes(StandardCharsets.UTF_8);
            OutputStream out = s.getOutputStream();
            byte[] hdr = {0, 0, (byte) (payload.length >>> 8), (byte) payload.length};
            try {
                out.write(hdr);
                out.write(payload);
                out.flush();
            } catch (Exception e) {
                // The server may already have closed the connection; the read below reports it.
            }
            InputStream in = s.getInputStream();
            int b;
            try {
                b = in.read();
            } catch (Exception e) {
                return "closed_without_response:" + e.getClass().getSimpleName();
            }
            if (b < 0) {
                return "closed_without_response";
            }
            return "responded";
        } catch (Exception e) {
            return "failed:" + e.getClass().getSimpleName();
        } finally {
            close(s);
        }
    }

    private static void close(LocalSocket s) {
        try {
            s.close();
        } catch (Exception e) {
            // best effort
        }
    }
}
