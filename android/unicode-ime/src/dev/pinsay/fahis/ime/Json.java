package dev.pinsay.fahis.ime;

import java.nio.ByteBuffer;
import java.nio.CharBuffer;
import java.nio.charset.CharacterCodingException;
import java.nio.charset.CharsetDecoder;
import java.nio.charset.CodingErrorAction;
import java.nio.charset.StandardCharsets;
import java.util.LinkedHashMap;
import java.util.Map;

/**
 * A strict parser for the flat JSON objects of protocol 1: one object whose values are strings, booleans or
 * non-negative integers. Duplicate members, nested values, null, fractions, exponents, invalid UTF-8, lone
 * surrogates and trailing data are rejected. Kept free of android.* so it is tested on a desktop JVM.
 */
final class Json {
    private final String s;
    private int i;

    private Json(String s) {
        this.s = s;
    }

    static final class ParseException extends Exception {
        private static final long serialVersionUID = 1L;

        ParseException(String msg) {
            super(msg);
        }
    }

    /** Parses one flat object from strict UTF-8 bytes. Values are String, Boolean or Long. */
    static Map<String, Object> parseObject(byte[] utf8) throws ParseException {
        CharsetDecoder dec = StandardCharsets.UTF_8.newDecoder()
                .onMalformedInput(CodingErrorAction.REPORT)
                .onUnmappableCharacter(CodingErrorAction.REPORT);
        CharBuffer chars;
        try {
            chars = dec.decode(ByteBuffer.wrap(utf8));
        } catch (CharacterCodingException e) {
            throw new ParseException("payload is not valid UTF-8");
        }
        Json p = new Json(chars.toString());
        p.ws();
        Map<String, Object> m = p.object();
        p.ws();
        if (p.i != p.s.length()) {
            throw new ParseException("trailing data");
        }
        return m;
    }

    private Map<String, Object> object() throws ParseException {
        expect('{');
        Map<String, Object> m = new LinkedHashMap<>();
        ws();
        if (peek() == '}') {
            i++;
            return m;
        }
        while (true) {
            ws();
            String key = string();
            ws();
            expect(':');
            ws();
            Object v = value();
            if (m.containsKey(key)) {
                throw new ParseException("duplicate member");
            }
            m.put(key, v);
            ws();
            char c = next();
            if (c == '}') {
                return m;
            }
            if (c != ',') {
                throw new ParseException("expected , or }");
            }
        }
    }

    private Object value() throws ParseException {
        char c = peek();
        if (c == '"') {
            return string();
        }
        if (c == 't') {
            literal("true");
            return Boolean.TRUE;
        }
        if (c == 'f') {
            literal("false");
            return Boolean.FALSE;
        }
        if (c >= '0' && c <= '9') {
            return integer();
        }
        throw new ParseException("unsupported value");
    }

    private Long integer() throws ParseException {
        int start = i;
        if (peek() == '0') {
            i++;
        } else {
            while (i < s.length() && s.charAt(i) >= '0' && s.charAt(i) <= '9') {
                i++;
                if (i - start > 9) {
                    throw new ParseException("integer too large");
                }
            }
        }
        if (i < s.length() && (s.charAt(i) == '.' || s.charAt(i) == 'e' || s.charAt(i) == 'E'
                || (s.charAt(i) >= '0' && s.charAt(i) <= '9'))) {
            throw new ParseException("only plain non-negative integers are accepted");
        }
        return Long.parseLong(s.substring(start, i));
    }

    private void literal(String word) throws ParseException {
        if (!s.startsWith(word, i)) {
            throw new ParseException("bad literal");
        }
        i += word.length();
    }

    private String string() throws ParseException {
        expect('"');
        StringBuilder b = new StringBuilder();
        while (true) {
            char c = next();
            if (c == '"') {
                break;
            }
            if (c < 0x20) {
                throw new ParseException("control character in string");
            }
            if (c != '\\') {
                b.append(c);
                continue;
            }
            char e = next();
            switch (e) {
                case '"': b.append('"'); break;
                case '\\': b.append('\\'); break;
                case '/': b.append('/'); break;
                case 'b': b.append('\b'); break;
                case 'f': b.append('\f'); break;
                case 'n': b.append('\n'); break;
                case 'r': b.append('\r'); break;
                case 't': b.append('\t'); break;
                case 'u': b.append(hex4()); break;
                default: throw new ParseException("bad escape");
            }
        }
        String out = b.toString();
        if (!wellFormed(out)) {
            throw new ParseException("lone surrogate");
        }
        return out;
    }

    private char hex4() throws ParseException {
        if (i + 4 > s.length()) {
            throw new ParseException("short unicode escape");
        }
        int v = 0;
        for (int k = 0; k < 4; k++) {
            int d = Character.digit(s.charAt(i + k), 16);
            if (d < 0) {
                throw new ParseException("bad unicode escape");
            }
            v = (v << 4) | d;
        }
        i += 4;
        return (char) v;
    }

    static boolean wellFormed(String t) {
        for (int k = 0; k < t.length(); k++) {
            char c = t.charAt(k);
            if (Character.isHighSurrogate(c)) {
                if (k + 1 >= t.length() || !Character.isLowSurrogate(t.charAt(k + 1))) {
                    return false;
                }
                k++;
            } else if (Character.isLowSurrogate(c)) {
                return false;
            }
        }
        return true;
    }

    private void ws() {
        while (i < s.length()) {
            char c = s.charAt(i);
            if (c != ' ' && c != '\t' && c != '\n' && c != '\r') {
                return;
            }
            i++;
        }
    }

    private char peek() throws ParseException {
        if (i >= s.length()) {
            throw new ParseException("unexpected end");
        }
        return s.charAt(i);
    }

    private char next() throws ParseException {
        char c = peek();
        i++;
        return c;
    }

    private void expect(char c) throws ParseException {
        if (next() != c) {
            throw new ParseException("expected " + c);
        }
    }

    /** Quotes an ASCII-safe value (request IDs and statuses are validated to a safe charset before this). */
    static String quoteSafe(String v) {
        return "\"" + v + "\"";
    }
}
