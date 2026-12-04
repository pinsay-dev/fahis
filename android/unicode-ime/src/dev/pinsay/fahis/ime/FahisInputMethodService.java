package dev.pinsay.fahis.ime;

import android.inputmethodservice.InputMethodService;
import android.os.Handler;
import android.os.Looper;
import android.os.Process;
import android.text.InputType;
import android.view.inputmethod.EditorInfo;
import android.view.inputmethod.InputConnection;

import java.io.IOException;
import java.util.concurrent.CountDownLatch;
import java.util.concurrent.TimeUnit;
import java.util.concurrent.atomic.AtomicInteger;

/**
 * The Fahis input method (SPEC 13.3). It shows no keyboard; it commits text received over the authenticated
 * abstract socket into the focused editor, on the IME main thread. Bound only by the system
 * (android.permission.BIND_INPUT_METHOD in the manifest).
 */
public final class FahisInputMethodService extends InputMethodService implements Channel.Editor {
    static final long EDIT_TIMEOUT_MS = 5_000;

    private Handler main;
    private ImeServer server;
    private volatile boolean inputActive;

    @Override
    public void onCreate() {
        super.onCreate();
        main = new Handler(Looper.getMainLooper());
        int userId = Policy.userIdOf(Process.myUid());
        try {
            server = new ImeServer(Policy.socketName(userId), Session.TOKENS, this);
            Thread t = new Thread(server, "fahis-ime-server");
            t.start();
        } catch (IOException e) {
            server = null; // the host sees a refused connection and reports the IME unavailable
        }
    }

    @Override
    public void onDestroy() {
        if (server != null) {
            server.stop();
            server = null;
        }
        Session.TOKENS.reset();
        super.onDestroy();
    }

    @Override
    public boolean onEvaluateInputViewShown() {
        return false;
    }

    @Override
    public boolean onEvaluateFullscreenMode() {
        return false;
    }

    @Override
    public void onStartInput(EditorInfo attribute, boolean restarting) {
        super.onStartInput(attribute, restarting);
        inputActive = attribute != null && attribute.inputType != InputType.TYPE_NULL;
    }

    @Override
    public void onFinishInput() {
        inputActive = false;
        super.onFinishInput();
    }

    /** Called on a channel thread; runs the edit on the main thread and waits a bounded time. */
    @Override
    public String apply(final boolean replace, final String text) {
        final AtomicInteger state = new AtomicInteger(0); // 0 queued, 1 running, 2 abandoned
        final String[] result = {Messages.ERROR};
        final CountDownLatch done = new CountDownLatch(1);
        main.post(() -> {
            if (!state.compareAndSet(0, 1)) {
                return;
            }
            try {
                result[0] = applyOnMain(replace, text);
            } catch (RuntimeException e) {
                result[0] = Messages.ERROR;
            } finally {
                done.countDown();
            }
        });
        try {
            if (done.await(EDIT_TIMEOUT_MS, TimeUnit.MILLISECONDS)) {
                return result[0];
            }
        } catch (InterruptedException e) {
            Thread.currentThread().interrupt();
        }
        state.compareAndSet(0, 2);
        return Messages.ERROR; // the host treats error as an uncertain outcome and never re-sends
    }

    private String applyOnMain(boolean replace, String text) {
        InputConnection ic = getCurrentInputConnection();
        if (!inputActive || ic == null) {
            return Messages.NO_EDITOR;
        }
        return Replacer.apply(new IcConnection(ic), replace, text);
    }
}
