package dev.pinsay.fahis.ime;

/**
 * Text entry with replace or append semantics (SPEC 13.3 "Input replacement"). Replacement commits only after the
 * editor proves, through two independent reads, that the selection covers its whole content; otherwise it
 * answers "unsupported" and never commits. Runs on the IME thread. Free of android.* for desktop tests.
 */
final class Replacer {
    /** The subset of android.view.inputmethod.InputConnection used here. */
    interface EditorConnection {
        boolean beginBatchEdit();

        boolean endBatchEdit();

        /** The editor's full text, or null when the editor gives none or only a part. */
        Extract extract();

        boolean setSelection(int start, int end);

        /** performContextMenuAction(android.R.id.selectAll). */
        boolean selectAll();

        CharSequence textBeforeCursor(int n);

        CharSequence textAfterCursor(int n);

        boolean commitText(String text);
    }

    /** A full extract of the editor content (ExtractedText with startOffset 0 and no partial range). */
    static final class Extract {
        final String text;
        final int selStart;
        final int selEnd;

        Extract(String text, int selStart, int selEnd) {
            this.text = text;
            this.selStart = Math.min(selStart, selEnd);
            this.selEnd = Math.max(selStart, selEnd);
        }
    }

    private Replacer() {}

    static String apply(EditorConnection c, boolean replace, String text) {
        if (!c.beginBatchEdit()) {
            return Messages.NO_EDITOR;
        }
        try {
            if (replace && !selectWhole(c)) {
                return Messages.UNSUPPORTED;
            }
            return c.commitText(text) ? Messages.OK : Messages.ERROR;
        } finally {
            c.endBatchEdit();
        }
    }

    /** Selects the whole content and verifies it; false means the clear cannot be done safely. */
    static boolean selectWhole(EditorConnection c) {
        Extract e = c.extract();
        if (e == null) {
            return false;
        }
        int len = e.text.length();
        if (len > 0) {
            boolean ok = c.setSelection(0, len) && selectionIsWhole(c, len);
            if (!ok) {
                ok = c.selectAll() && selectionIsWhole(c, len);
            }
            if (!ok) {
                return false;
            }
        }
        // Independent check: nothing before the selection start and nothing after its end.
        CharSequence before = c.textBeforeCursor(1);
        CharSequence after = c.textAfterCursor(1);
        return before != null && before.length() == 0 && after != null && after.length() == 0;
    }

    private static boolean selectionIsWhole(EditorConnection c, int len) {
        Extract e = c.extract();
        return e != null && e.text.length() == len && e.selStart == 0 && e.selEnd == len;
    }
}
