package dev.pinsay.fahis.ime;

import java.io.ByteArrayInputStream;
import java.io.ByteArrayOutputStream;
import java.io.Closeable;
import java.io.EOFException;
import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;
import java.io.PipedInputStream;
import java.io.PipedOutputStream;
import java.nio.charset.StandardCharsets;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.Base64;
import java.util.List;
import java.util.concurrent.atomic.AtomicInteger;
import java.util.concurrent.atomic.AtomicLong;

/**
 * Desktop-JVM tests for the IME's platform-free logic (run by build.sh before packaging). No test framework: a
 * failed check throws and the process exits non-zero.
 */
public final class HostTests {
    private static int checks;

    public static void main(String[] args) throws Exception {
        wire();
        json();
        messages();
        policy();
        tokenStore();
        tokenReader();
        channelPeerCredentials();
        channelAuthAndCommands();
        channelRotation();
        replacer();
        System.out.println("host tests: ok (" + checks + " checks)");
    }

    // ---- helpers ----

    static void check(boolean cond, String what) {
        checks++;
        if (!cond) {
            throw new AssertionError("FAILED: " + what);
        }
    }

    interface Body {
        void run() throws Exception;
    }

    static void throwsIO(Body b, String what) throws Exception {
        try {
            b.run();
        } catch (IOException e) {
            checks++;
            return;
        }
        throw new AssertionError("FAILED (no IOException): " + what);
    }

    static void bad(Body b, String what) throws Exception {
        try {
            b.run();
        } catch (Messages.BadMessage | Json.ParseException e) {
            checks++;
            return;
        }
        throw new AssertionError("FAILED (accepted): " + what);
    }

    static byte[] utf8(String s) {
        return s.getBytes(StandardCharsets.UTF_8);
    }

    static byte[] frame(byte[] payload) throws IOException {
        ByteArrayOutputStream o = new ByteArrayOutputStream();
        Wire.writeFrame(o, payload);
        return o.toByteArray();
    }

    static byte[] token(int seed) {
        byte[] t = new byte[32];
        for (int i = 0; i < t.length; i++) {
            t[i] = (byte) (seed * 31 + i);
        }
        return t;
    }

    static String authJson(byte[] tok) {
        return "{\"v\":1,\"token\":\"" + Base64.getEncoder().encodeToString(tok) + "\"}";
    }

    // ---- Wire ----

    static void wire() throws Exception {
        byte[] p = utf8("{\"a\":1}");
        byte[] f = frame(p);
        check(f.length == 4 + p.length && f[0] == 0 && f[3] == p.length, "frame header is 4-byte big-endian");
        check(Arrays.equals(Wire.readFrame(new ByteArrayInputStream(f)), p), "frame round trip");
        check(Wire.readFrame(new ByteArrayInputStream(new byte[0])) == null, "clean EOF gives null");
        throwsIO(() -> Wire.readFrame(new ByteArrayInputStream(new byte[] {0, 0, 0, 0})), "zero length rejected");
        throwsIO(() -> Wire.readFrame(new ByteArrayInputStream(new byte[] {0, 2, 0, 1})), "128 KiB + 1 rejected");
        throwsIO(() -> Wire.readFrame(new ByteArrayInputStream(new byte[] {(byte) 0x80, 0, 0, 1})),
                "negative length rejected");
        throwsIO(() -> Wire.readFrame(new ByteArrayInputStream(new byte[] {0, 0, 0, 5, 1})), "truncated frame");
        throwsIO(() -> Wire.readFrame(new ByteArrayInputStream(new byte[] {0, 0})), "truncated header");
        byte[] max = new byte[Wire.MAX_FRAME];
        Arrays.fill(max, (byte) ' ');
        check(Wire.readFrame(new ByteArrayInputStream(frame(max))).length == Wire.MAX_FRAME, "128 KiB accepted");
        throwsIO(() -> Wire.writeFrame(new ByteArrayOutputStream(), new byte[Wire.MAX_FRAME + 1]),
                "writer refuses oversize");
        try {
            Wire.readFrame(new ByteArrayInputStream(new byte[] {0, 0, 0, 5, 1}));
        } catch (EOFException e) {
            checks++;
        }
    }

    // ---- Json ----

    static void json() throws Exception {
        check(Json.parseObject(utf8(" {\"a\" : \"x\\u0041\\n\", \"b\":true,\"c\":0,\"d\":123} ")).size() == 4,
                "flat object parses");
        check("xA\n".equals(Json.parseObject(utf8("{\"a\":\"x\\u0041\\n\"}")).get("a")), "escapes decode");
        check("\uD83D\uDE00".equals(Json.parseObject(utf8("{\"a\":\"\\ud83d\\ude00\"}")).get("a")),
                "surrogate pair escape");
        bad(() -> Json.parseObject(utf8("{\"a\":1,\"a\":2}")), "duplicate member");
        bad(() -> Json.parseObject(utf8("{\"a\":{}}")), "nested object");
        bad(() -> Json.parseObject(utf8("{\"a\":[1]}")), "array");
        bad(() -> Json.parseObject(utf8("{\"a\":null}")), "null");
        bad(() -> Json.parseObject(utf8("{\"a\":1.5}")), "fraction");
        bad(() -> Json.parseObject(utf8("{\"a\":1e3}")), "exponent");
        bad(() -> Json.parseObject(utf8("{\"a\":-1}")), "negative");
        bad(() -> Json.parseObject(utf8("{\"a\":01}")), "leading zero");
        bad(() -> Json.parseObject(utf8("{\"a\":1}x")), "trailing data");
        bad(() -> Json.parseObject(utf8("{\"a\":1}{}")), "two objects");
        bad(() -> Json.parseObject(utf8("{\"a\":\"\\ud800\"}")), "lone high surrogate");
        bad(() -> Json.parseObject(utf8("{\"a\":\"\\udc00x\"}")), "lone low surrogate");
        bad(() -> Json.parseObject(utf8("{\"a\":\"x\ny\"}")), "raw control character");
        bad(() -> Json.parseObject(new byte[] {'{', '"', 'a', '"', ':', '"', (byte) 0xC3, '"', '}'}), "bad UTF-8");
        bad(() -> Json.parseObject(new byte[] {'{', '"', 'a', '"', ':', '"', (byte) 0xED, (byte) 0xA0,
                (byte) 0x80, '"', '}'}), "UTF-8 encoded surrogate");
        bad(() -> Json.parseObject(utf8("{\"a\":12345678901}")), "integer too large");
        bad(() -> Json.parseObject(utf8("{\"a\":TRUE}")), "case-varied literal");
        bad(() -> Json.parseObject(utf8("{\"a\":\"\\x\"}")), "bad escape");
        bad(() -> Json.parseObject(utf8("{\"a\":1,}")), "trailing comma");
    }

    // ---- Messages ----

    static void messages() throws Exception {
        byte[] tok = token(1);
        check(Arrays.equals(Messages.parseAuth(utf8(authJson(tok))), tok), "auth parses");
        bad(() -> Messages.parseAuth(utf8(authJson(new byte[31]))), "31-byte token");
        bad(() -> Messages.parseAuth(utf8(authJson(new byte[33]))), "33-byte token");
        bad(() -> Messages.parseAuth(utf8("{\"v\":2,\"token\":\"" + Base64.getEncoder().encodeToString(tok)
                + "\"}")), "protocol 2");
        bad(() -> Messages.parseAuth(utf8("{\"token\":\"" + Base64.getEncoder().encodeToString(tok) + "\"}")),
                "missing v");
        bad(() -> Messages.parseAuth(utf8("{\"v\":1,\"token\":\"" + Base64.getEncoder().encodeToString(tok)
                + "\",\"x\":1}")), "unknown member");
        bad(() -> Messages.parseAuth(utf8("{\"v\":1,\"token\":\"***\"}")), "non-base64 token");
        bad(() -> Messages.parseAuth(utf8("{\"v\":true,\"token\":\"x\"}")), "v not a number");

        Messages.Command c = Messages.parseCommand(utf8(
                "{\"v\":1,\"id\":\"r-1\",\"replace\":true,\"text\":\"\u0645\u0631\u062d\u0628\u0627\"}"));
        check("r-1".equals(c.id) && c.replace && "\u0645\u0631\u062d\u0628\u0627".equals(c.text), "command parses");
        bad(() -> Messages.parseCommand(utf8("{\"v\":1,\"id\":\"r 1\",\"replace\":true,\"text\":\"\"}")),
                "id with space");
        bad(() -> Messages.parseCommand(utf8("{\"v\":1,\"id\":\"\",\"replace\":true,\"text\":\"\"}")), "empty id");
        bad(() -> Messages.parseCommand(utf8("{\"v\":1,\"id\":\"r\",\"replace\":1,\"text\":\"\"}")),
                "replace not boolean");
        bad(() -> Messages.parseCommand(utf8("{\"v\":1,\"id\":\"r\",\"replace\":true}")), "missing text");
        char[] big = new char[Wire.MAX_TEXT_BYTES];
        Arrays.fill(big, 'a');
        String ok64 = new String(big);
        check(Messages.parseCommand(utf8("{\"v\":1,\"id\":\"r\",\"replace\":false,\"text\":\"" + ok64 + "\"}"))
                .text.length() == Wire.MAX_TEXT_BYTES, "64 KiB text accepted");
        bad(() -> Messages.parseCommand(utf8("{\"v\":1,\"id\":\"r\",\"replace\":false,\"text\":\"" + ok64
                + "a\"}")), "64 KiB + 1 rejected");
        // 64 KiB limit counts UTF-8 bytes: 21846 Arabic letters are 43692 bytes (ok); 32769 are 65538 (rejected).
        StringBuilder ar = new StringBuilder();
        for (int i = 0; i < 32769; i++) {
            ar.append('\u0645');
        }
        bad(() -> Messages.parseCommand(utf8("{\"v\":1,\"id\":\"r\",\"replace\":false,\"text\":\"" + ar + "\"}")),
                "64 KiB counted in UTF-8 bytes");
        check("{\"id\":\"r-1\",\"status\":\"ok\",\"codePoints\":3}".equals(
                new String(Messages.response("r-1", Messages.OK, 3), StandardCharsets.UTF_8)), "response shape");
        check("r-9".equals(Messages.idOrEmpty(utf8("{\"v\":7,\"id\":\"r-9\"}"))), "id recovered from bad command");
        check("".equals(Messages.idOrEmpty(utf8("nonsense"))), "no id from garbage");
    }

    // ---- Policy ----

    static void policy() {
        check(Policy.trustedUid(0), "root trusted");
        check(Policy.trustedUid(2000), "shell trusted");
        int[] refused = {1000, 1001, 2001, 10000, 10123, 99999, 1002000, 1010123, -1, Integer.MAX_VALUE};
        for (int uid : refused) {
            check(!Policy.trustedUid(uid), "uid " + uid + " refused");
        }
        byte[] a = token(3);
        check(Policy.tokenEquals(a, a.clone()), "equal tokens");
        byte[] b = a.clone();
        b[31] ^= 1;
        check(!Policy.tokenEquals(a, b), "last byte differs");
        check(!Policy.tokenEquals(a, null), "null candidate");
        check(!Policy.tokenEquals(null, a), "no token");
        check(!Policy.tokenEquals(a, new byte[31]), "short candidate");
        check(Policy.userIdOf(10123) == 0 && Policy.userIdOf(1010123) == 10, "user id from uid");
        check("fahis_ime_v1_10".equals(Policy.socketName(10)), "socket name");
    }

    // ---- TokenStore ----

    static final class Closer implements Closeable {
        boolean closed;

        @Override
        public void close() {
            closed = true;
        }
    }

    static void tokenStore() throws Exception {
        AtomicLong now = new AtomicLong(1_000);
        TokenStore s = new TokenStore(now::get);
        Closer ch1 = new Closer();
        check(!s.authenticate(token(1), ch1), "no token provisioned");
        s.beginProvision();
        s.endProvision(token(1));
        check(!s.authenticate(token(2), ch1), "wrong token refused");
        check(s.hasToken(), "wrong token does not consume");
        check(s.authenticate(token(1), ch1), "right token accepted");
        check(!s.hasToken(), "token consumed");
        check(!s.authenticate(token(1), new Closer()), "token is single use");

        s.beginProvision();
        s.endProvision(token(4));
        check(ch1.closed, "rotation closes the authenticated channel");

        s.beginProvision();
        s.endProvision(null);
        check(s.hasToken(), "failed provisioning keeps the current token");

        now.addAndGet(TokenStore.TOKEN_TTL_MS + 1);
        check(!s.authenticate(token(4), new Closer()), "expired token refused");
        check(!s.hasToken(), "expired token wiped");

        // Authentication waits for an in-flight provisioning.
        s.beginProvision();
        Thread t = new Thread(() -> {
            try {
                Thread.sleep(200);
            } catch (InterruptedException e) {
                return;
            }
            s.endProvision(token(5));
        });
        t.start();
        check(s.authenticate(token(5), new Closer()), "auth waits for pending provisioning");
        t.join();

        Closer ch2 = new Closer();
        s.beginProvision();
        s.endProvision(token(6));
        check(s.authenticate(token(6), ch2), "accepted before reset");
        s.reset();
        check(ch2.closed && !s.hasToken(), "reset closes channels and wipes");
    }

    // ---- TokenReader ----

    static final class ScriptSource implements TokenReader.Source {
        private final List<Object> steps = new ArrayList<>(); // byte[] chunk, Integer -1 for EOF, IOException

        ScriptSource add(Object o) {
            steps.add(o);
            return this;
        }

        @Override
        public int read(byte[] buf, int off, int len, long deadlineNanos) throws IOException {
            if (steps.isEmpty()) {
                throw new IOException("deadline");
            }
            Object o = steps.get(0);
            if (o instanceof IOException) {
                throw (IOException) o;
            }
            if (o instanceof Integer) {
                return (Integer) o;
            }
            byte[] chunk = (byte[]) o;
            int n = Math.min(len, chunk.length);
            System.arraycopy(chunk, 0, buf, off, n);
            if (n == chunk.length) {
                steps.remove(0);
            } else {
                steps.set(0, Arrays.copyOfRange(chunk, n, chunk.length));
            }
            return n;
        }
    }

    static void tokenReader() throws Exception {
        long dl = System.nanoTime() + 1_000_000_000L;
        byte[] t = token(7);
        check(Arrays.equals(TokenReader.read(new ScriptSource().add(t).add(-1), dl), t), "exactly 32 bytes");
        check(Arrays.equals(TokenReader.read(new ScriptSource().add(Arrays.copyOf(t, 10))
                .add(Arrays.copyOfRange(t, 10, 32)).add(-1), dl), t), "32 bytes in chunks");
        throwsIO(() -> TokenReader.read(new ScriptSource().add(Arrays.copyOf(t, 31)).add(-1), dl), "31 bytes");
        throwsIO(() -> TokenReader.read(new ScriptSource().add(new byte[33]).add(-1), dl), "33 bytes");
        throwsIO(() -> TokenReader.read(new ScriptSource().add(t), dl), "no EOF before the deadline");
        throwsIO(() -> TokenReader.read(new ScriptSource().add(Arrays.copyOf(t, 5)), dl), "stall before 32 bytes");
        throwsIO(() -> TokenReader.read(new ScriptSource().add(-1), dl), "empty");
    }

    // ---- Channel ----

    static final class FakeTransport implements Channel.Transport {
        final int uid;
        final InputStream in;
        final ByteArrayOutputStream out = new ByteArrayOutputStream();
        final AtomicInteger reads = new AtomicInteger();
        final List<Integer> timeouts = new ArrayList<>();
        volatile boolean closed;
        Closeable alsoClose; // the writer side of a pipe, so a blocked reader wakes

        FakeTransport(int uid, InputStream in) {
            this.uid = uid;
            this.in = in;
        }

        @Override
        public int peerUid() {
            return uid;
        }

        @Override
        public InputStream in() {
            return new InputStream() {
                @Override
                public int read() throws IOException {
                    reads.incrementAndGet();
                    return in.read();
                }

                @Override
                public int read(byte[] b, int off, int len) throws IOException {
                    reads.incrementAndGet();
                    return in.read(b, off, len);
                }
            };
        }

        @Override
        public OutputStream out() {
            return out;
        }

        @Override
        public void setReadTimeoutMs(int ms) {
            timeouts.add(ms);
        }

        @Override
        public void close() throws IOException {
            closed = true;
            if (alsoClose != null) {
                alsoClose.close();
            }
            in.close();
        }
    }

    static final class RecordingEditor implements Channel.Editor {
        final List<String> calls = new ArrayList<>();
        String status = Messages.OK;

        @Override
        public String apply(boolean replace, String text) {
            calls.add(replace + ":" + text);
            return status;
        }
    }

    static List<String> responses(byte[] out) throws IOException {
        List<String> r = new ArrayList<>();
        ByteArrayInputStream in = new ByteArrayInputStream(out);
        byte[] f;
        while ((f = Wire.readFrame(in)) != null) {
            r.add(new String(f, StandardCharsets.UTF_8));
        }
        return r;
    }

    static byte[] concat(byte[]... parts) {
        ByteArrayOutputStream o = new ByteArrayOutputStream();
        for (byte[] p : parts) {
            o.write(p, 0, p.length);
        }
        return o.toByteArray();
    }

    static void channelPeerCredentials() throws Exception {
        int[] appUids = {10123, 1000, 1010123, 2001};
        for (int uid : appUids) {
            TokenStore s = new TokenStore(() -> 0);
            s.beginProvision();
            s.endProvision(token(1));
            RecordingEditor ed = new RecordingEditor();
            // Even with the right token in the stream, an untrusted peer is closed before any byte is read.
            byte[] input = concat(frame(utf8(authJson(token(1)))),
                    frame(utf8("{\"v\":1,\"id\":\"r\",\"replace\":false,\"text\":\"x\"}")));
            FakeTransport tr = new FakeTransport(uid, new ByteArrayInputStream(input));
            new Channel(tr, s, ed).run();
            check(tr.reads.get() == 0, "uid " + uid + ": nothing read");
            check(tr.out.size() == 0, "uid " + uid + ": nothing written");
            check(tr.closed, "uid " + uid + ": closed");
            check(ed.calls.isEmpty(), "uid " + uid + ": editor untouched");
            check(s.hasToken(), "uid " + uid + ": token not consumed");
        }
    }

    static void channelAuthAndCommands() throws Exception {
        String arabic = "\u0645\u0631\u062d\u0628\u0627 \u0628\u0627\u0644\u0639\u0627\u0644\u0645 \u0661\u0662\u0663";
        for (int uid : new int[] {2000, 0}) {
            TokenStore s = new TokenStore(() -> 0);
            s.beginProvision();
            s.endProvision(token(1));
            RecordingEditor ed = new RecordingEditor();
            byte[] input = concat(frame(utf8(authJson(token(1)))),
                    frame(utf8("{\"v\":1,\"id\":\"a1\",\"replace\":true,\"text\":\"" + arabic + "\"}")),
                    frame(utf8("{\"v\":1,\"id\":\"a2\",\"replace\":false,\"text\":\"\\ud83d\\ude00x\"}")));
            FakeTransport tr = new FakeTransport(uid, new ByteArrayInputStream(input));
            new Channel(tr, s, ed).run();
            List<String> r = responses(tr.out.toByteArray());
            check(r.size() == 3, "uid " + uid + ": three responses");
            check(r.get(0).equals("{\"id\":\"\",\"status\":\"ok\",\"codePoints\":0}"), "auth ok response");
            check(r.get(1).equals("{\"id\":\"a1\",\"status\":\"ok\",\"codePoints\":17}"), "arabic code points");
            check(r.get(2).equals("{\"id\":\"a2\",\"status\":\"ok\",\"codePoints\":2}"), "astral code points");
            check(ed.calls.size() == 2 && ed.calls.get(0).equals("true:" + arabic), "editor got the text");
            check(tr.timeouts.equals(Arrays.asList(Channel.AUTH_TIMEOUT_MS, Channel.IDLE_TIMEOUT_MS)),
                    "auth then 60 s idle timeout");
            check(tr.closed, "closed at EOF");
        }

        // Wrong token: error response, nothing else read or applied.
        TokenStore s = new TokenStore(() -> 0);
        s.beginProvision();
        s.endProvision(token(1));
        RecordingEditor ed = new RecordingEditor();
        FakeTransport tr = new FakeTransport(2000, new ByteArrayInputStream(concat(frame(utf8(authJson(token(2)))),
                frame(utf8("{\"v\":1,\"id\":\"r\",\"replace\":false,\"text\":\"x\"}")))));
        new Channel(tr, s, ed).run();
        List<String> r = responses(tr.out.toByteArray());
        check(r.size() == 1 && r.get(0).equals("{\"id\":\"\",\"status\":\"error\",\"codePoints\":0}"),
                "wrong token: one error response");
        check(ed.calls.isEmpty() && tr.closed, "wrong token: editor untouched, closed");

        // Command before auth is treated as a bad auth frame.
        s = new TokenStore(() -> 0);
        s.beginProvision();
        s.endProvision(token(1));
        tr = new FakeTransport(2000, new ByteArrayInputStream(frame(utf8(
                "{\"v\":1,\"id\":\"r\",\"replace\":false,\"text\":\"x\"}"))));
        new Channel(tr, s, ed).run();
        check(responses(tr.out.toByteArray()).get(0).contains("\"status\":\"error\"") && ed.calls.isEmpty(),
                "command before auth refused");

        // Malformed command after auth: error with the id, then closed; later frames not applied.
        s = new TokenStore(() -> 0);
        s.beginProvision();
        s.endProvision(token(1));
        tr = new FakeTransport(2000, new ByteArrayInputStream(concat(frame(utf8(authJson(token(1)))),
                frame(utf8("{\"v\":1,\"id\":\"b1\",\"replace\":\"yes\",\"text\":\"x\"}")),
                frame(utf8("{\"v\":1,\"id\":\"b2\",\"replace\":false,\"text\":\"x\"}")))));
        new Channel(tr, s, ed).run();
        r = responses(tr.out.toByteArray());
        check(r.size() == 2 && r.get(1).equals("{\"id\":\"b1\",\"status\":\"error\",\"codePoints\":0}"),
                "bad command answered with its id");
        check(ed.calls.isEmpty(), "bad command and later frames not applied");

        // Editor statuses pass through; code points only for ok.
        for (String st : new String[] {Messages.UNSUPPORTED, Messages.NO_EDITOR, Messages.ERROR}) {
            s = new TokenStore(() -> 0);
            s.beginProvision();
            s.endProvision(token(1));
            RecordingEditor e2 = new RecordingEditor();
            e2.status = st;
            tr = new FakeTransport(2000, new ByteArrayInputStream(concat(frame(utf8(authJson(token(1)))),
                    frame(utf8("{\"v\":1,\"id\":\"s\",\"replace\":true,\"text\":\"abc\"}")))));
            new Channel(tr, s, e2).run();
            check(responses(tr.out.toByteArray()).get(1).equals("{\"id\":\"s\",\"status\":\"" + st
                    + "\",\"codePoints\":0}"), "status " + st);
        }
    }

    static void channelRotation() throws Exception {
        TokenStore s = new TokenStore(() -> 0);
        s.beginProvision();
        s.endProvision(token(1));
        PipedOutputStream host = new PipedOutputStream();
        PipedInputStream dev = new PipedInputStream(host, 1 << 18);
        FakeTransport tr = new FakeTransport(2000, dev);
        tr.alsoClose = host;
        Channel ch = new Channel(tr, s, new RecordingEditor());
        Thread t = new Thread(ch);
        t.start();
        host.write(frame(utf8(authJson(token(1)))));
        host.flush();
        long until = System.currentTimeMillis() + 2000;
        while (tr.out.size() == 0 && System.currentTimeMillis() < until) {
            Thread.sleep(10);
        }
        check(tr.out.size() > 0 && !ch.isClosed(), "authenticated and open");
        s.beginProvision();
        s.endProvision(token(2));
        t.join(2000);
        check(!t.isAlive() && tr.closed, "rotation closed the open channel");
    }

    // ---- Replacer ----

    /** A TextView-like editor with switches for unsupported behaviours. */
    static final class FakeEditor implements Replacer.EditorConnection {
        StringBuilder content = new StringBuilder();
        int selStart;
        int selEnd;
        boolean extractable = true;
        boolean honoursSetSelection = true;
        boolean honoursSelectAll = true;
        int truncateExtractTo = -1;
        boolean batchOk = true;
        boolean commitOk = true;
        int batchDepth;
        int endCalls;
        final List<String> commits = new ArrayList<>();

        FakeEditor(String text) {
            content.append(text);
            selStart = selEnd = text.length();
        }

        @Override
        public boolean beginBatchEdit() {
            if (batchOk) {
                batchDepth++;
            }
            return batchOk;
        }

        @Override
        public boolean endBatchEdit() {
            endCalls++;
            batchDepth--;
            return true;
        }

        @Override
        public Replacer.Extract extract() {
            if (!extractable) {
                return null;
            }
            String t = content.toString();
            if (truncateExtractTo >= 0 && t.length() > truncateExtractTo) {
                t = t.substring(0, truncateExtractTo);
            }
            return new Replacer.Extract(t, Math.min(selStart, t.length()), Math.min(selEnd, t.length()));
        }

        @Override
        public boolean setSelection(int start, int end) {
            if (honoursSetSelection) {
                selStart = start;
                selEnd = end;
            }
            return true;
        }

        @Override
        public boolean selectAll() {
            if (honoursSelectAll) {
                selStart = 0;
                selEnd = content.length();
            }
            return honoursSelectAll;
        }

        @Override
        public CharSequence textBeforeCursor(int n) {
            return content.substring(Math.max(0, selStart - n), selStart);
        }

        @Override
        public CharSequence textAfterCursor(int n) {
            return content.substring(selEnd, Math.min(content.length(), selEnd + n));
        }

        @Override
        public boolean commitText(String text) {
            commits.add(text);
            if (!commitOk) {
                return false;
            }
            content.replace(selStart, selEnd, text);
            selStart = selEnd = selStart + text.length();
            return true;
        }
    }

    static void replacer() {
        FakeEditor e = new FakeEditor("old value");
        check(Messages.OK.equals(Replacer.apply(e, true, "\u0645\u0631\u062d\u0628\u0627")), "replace ok");
        check("\u0645\u0631\u062d\u0628\u0627".equals(e.content.toString()), "content replaced");
        check(e.batchDepth == 0 && e.endCalls == 1, "batch edit closed");

        e = new FakeEditor("");
        check(Messages.OK.equals(Replacer.apply(e, true, "x")) && "x".equals(e.content.toString()),
                "replace into empty field");

        e = new FakeEditor("abc");
        e.honoursSetSelection = false;
        check(Messages.OK.equals(Replacer.apply(e, true, "z")) && "z".equals(e.content.toString()),
                "selectAll fallback");

        e = new FakeEditor("abc");
        e.extractable = false;
        check(Messages.UNSUPPORTED.equals(Replacer.apply(e, true, "z")), "no extracted text: unsupported");
        check(e.commits.isEmpty() && "abc".equals(e.content.toString()), "unsupported never commits");
        check(e.batchDepth == 0, "batch edit closed after unsupported");

        e = new FakeEditor("abc");
        e.honoursSetSelection = false;
        e.honoursSelectAll = false;
        check(Messages.UNSUPPORTED.equals(Replacer.apply(e, true, "z")) && e.commits.isEmpty(),
                "selection cannot be made: unsupported, no commit");

        e = new FakeEditor("abcdef");
        e.truncateExtractTo = 3;
        check(Messages.UNSUPPORTED.equals(Replacer.apply(e, true, "z")) && e.commits.isEmpty(),
                "truncated extract caught by after-cursor check");

        e = new FakeEditor("abc");
        e.extractable = false;
        check(Messages.OK.equals(Replacer.apply(e, false, "d")) && "abcd".equals(e.content.toString()),
                "append needs no extract");

        e = new FakeEditor("abc");
        e.batchOk = false;
        check(Messages.NO_EDITOR.equals(Replacer.apply(e, true, "z")) && e.commits.isEmpty(),
                "dead connection: no_editor");

        e = new FakeEditor("abc");
        e.commitOk = false;
        check(Messages.ERROR.equals(Replacer.apply(e, true, "z")), "commit refused: error");
        check(e.batchDepth == 0, "batch edit closed after error");
    }
}
