package dev.pinsay.fahis.ime;

import java.nio.charset.StandardCharsets;
import java.util.Base64;
import java.util.Map;

/** Protocol 1 messages (SPEC 13.3). Every member is required and unknown members are rejected. */
final class Messages {
    static final String OK = "ok";
    static final String UNSUPPORTED = "unsupported";
    static final String NO_EDITOR = "no_editor";
    static final String ERROR = "error";

    /** The request ID of the authentication response. */
    static final String AUTH_ID = "";

    private Messages() {}

    static final class BadMessage extends Exception {
        private static final long serialVersionUID = 1L;

        BadMessage(String msg) {
            super(msg);
        }
    }

    static final class Command {
        final String id;
        final boolean replace;
        final String text;

        Command(String id, boolean replace, String text) {
            this.id = id;
            this.replace = replace;
            this.text = text;
        }
    }

    /** Parses {"v":1,"token":"<base64>"}; returns the 32 token bytes. */
    static byte[] parseAuth(byte[] payload) throws BadMessage {
        Map<String, Object> m = parse(payload);
        requireKeys(m, "v", "token");
        requireVersion(m);
        Object t = m.get("token");
        if (!(t instanceof String)) {
            throw new BadMessage("token must be a string");
        }
        byte[] token;
        try {
            token = Base64.getDecoder().decode((String) t);
        } catch (IllegalArgumentException e) {
            throw new BadMessage("token is not base64");
        }
        if (token.length != Wire.TOKEN_BYTES) {
            throw new BadMessage("token has the wrong length");
        }
        return token;
    }

    /** Parses {"v":1,"id":"<req>","replace":bool,"text":"..."}. */
    static Command parseCommand(byte[] payload) throws BadMessage {
        Map<String, Object> m = parse(payload);
        requireKeys(m, "v", "id", "replace", "text");
        requireVersion(m);
        Object id = m.get("id");
        Object replace = m.get("replace");
        Object text = m.get("text");
        if (!(id instanceof String) || !validID((String) id)) {
            throw new BadMessage("bad request id");
        }
        if (!(replace instanceof Boolean)) {
            throw new BadMessage("replace must be a boolean");
        }
        if (!(text instanceof String)) {
            throw new BadMessage("text must be a string");
        }
        if (((String) text).getBytes(StandardCharsets.UTF_8).length > Wire.MAX_TEXT_BYTES) {
            throw new BadMessage("text too long");
        }
        return new Command((String) id, (Boolean) replace, (String) text);
    }

    /** Extracts a request ID from a payload that failed full validation, so the error can be correlated. */
    static String idOrEmpty(byte[] payload) {
        try {
            Object id = parse(payload).get("id");
            if (id instanceof String && validID((String) id)) {
                return (String) id;
            }
        } catch (BadMessage e) {
            // fall through
        }
        return AUTH_ID;
    }

    static byte[] response(String id, String status, int codePoints) {
        String json = "{\"id\":" + Json.quoteSafe(id) + ",\"status\":" + Json.quoteSafe(status)
                + ",\"codePoints\":" + codePoints + "}";
        return json.getBytes(StandardCharsets.UTF_8);
    }

    /** Request IDs: 1 to 64 characters from [A-Za-z0-9._:-]. The empty ID is reserved for authentication. */
    static boolean validID(String id) {
        if (id.isEmpty() || id.length() > 64) {
            return false;
        }
        for (int k = 0; k < id.length(); k++) {
            char c = id.charAt(k);
            boolean ok = (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
                    || c == '.' || c == '_' || c == ':' || c == '-';
            if (!ok) {
                return false;
            }
        }
        return true;
    }

    private static Map<String, Object> parse(byte[] payload) throws BadMessage {
        try {
            return Json.parseObject(payload);
        } catch (Json.ParseException e) {
            throw new BadMessage("malformed JSON");
        }
    }

    private static void requireKeys(Map<String, Object> m, String... keys) throws BadMessage {
        if (m.size() != keys.length) {
            throw new BadMessage("unexpected members");
        }
        for (String k : keys) {
            if (!m.containsKey(k)) {
                throw new BadMessage("missing member");
            }
        }
    }

    private static void requireVersion(Map<String, Object> m) throws BadMessage {
        Object v = m.get("v");
        if (!(v instanceof Long) || (Long) v != Wire.PROTOCOL) {
            throw new BadMessage("unsupported protocol version");
        }
    }
}
