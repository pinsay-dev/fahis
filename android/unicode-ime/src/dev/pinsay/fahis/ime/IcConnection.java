package dev.pinsay.fahis.ime;

import android.view.inputmethod.ExtractedText;
import android.view.inputmethod.ExtractedTextRequest;
import android.view.inputmethod.InputConnection;

/** Replacer.EditorConnection over a real InputConnection. Called only on the IME main thread. */
final class IcConnection implements Replacer.EditorConnection {
    private final InputConnection ic;

    IcConnection(InputConnection ic) {
        this.ic = ic;
    }

    @Override
    public boolean beginBatchEdit() {
        return ic.beginBatchEdit();
    }

    @Override
    public boolean endBatchEdit() {
        return ic.endBatchEdit();
    }

    @Override
    public Replacer.Extract extract() {
        ExtractedText et = ic.getExtractedText(new ExtractedTextRequest(), 0);
        // A partial report (startOffset or partialStartOffset past 0) cannot prove the whole content is known.
        // A truncated report that still claims offset 0 is caught by Replacer's before/after-cursor check.
        if (et == null || et.text == null || et.startOffset != 0 || et.partialStartOffset > 0) {
            return null;
        }
        return new Replacer.Extract(et.text.toString(), et.selectionStart, et.selectionEnd);
    }

    @Override
    public boolean setSelection(int start, int end) {
        return ic.setSelection(start, end);
    }

    @Override
    public boolean selectAll() {
        return ic.performContextMenuAction(android.R.id.selectAll);
    }

    @Override
    public CharSequence textBeforeCursor(int n) {
        return ic.getTextBeforeCursor(n, 0);
    }

    @Override
    public CharSequence textAfterCursor(int n) {
        return ic.getTextAfterCursor(n, 0);
    }

    @Override
    public boolean commitText(String text) {
        return ic.commitText(text, 1);
    }
}
