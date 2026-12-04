package dev.pinsay.fahis.ime;

import java.security.MessageDigest;

/** Caller policy (SPEC 13.3). Only the adb shell (UID 2000) and root (UID 0) may provision tokens or connect. */
final class Policy {
    static final int ROOT_UID = 0;
    static final int SHELL_UID = 2000;
    /** android.os.UserHandle.PER_USER_RANGE. */
    static final int PER_USER_RANGE = 100000;

    private Policy() {}

    /** True only for root and the shell UID of the system user; app UIDs and other users' shell UIDs are refused. */
    static boolean trustedUid(int uid) {
        return uid == ROOT_UID || uid == SHELL_UID;
    }

    /** Constant-time token comparison. Both arrays must be TOKEN_BYTES long. */
    static boolean tokenEquals(byte[] expected, byte[] candidate) {
        if (expected == null || candidate == null || expected.length != Wire.TOKEN_BYTES
                || candidate.length != Wire.TOKEN_BYTES) {
            return false;
        }
        return MessageDigest.isEqual(expected, candidate);
    }

    /** The Android user ID of a kernel UID (UserHandle.getUserId). */
    static int userIdOf(int uid) {
        return uid / PER_USER_RANGE;
    }

    static String socketName(int userId) {
        return "fahis_ime_v1_" + userId;
    }
}
