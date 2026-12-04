package dev.pinsay.fahis.ime;

/** Process-wide state shared by the token provider and the input method service (same process). */
final class Session {
    /** Monotonic clock: wall-clock changes cannot extend a token's life. */
    static final TokenStore TOKENS = new TokenStore(() -> System.nanoTime() / 1_000_000L);

    private Session() {}
}
