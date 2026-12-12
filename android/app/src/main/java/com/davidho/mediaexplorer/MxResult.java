package com.davidho.mediaexplorer;

/** What MX Player says when it closes, as documented by its makers. */
final class MxResult {
    final boolean finished, failed;
    final int positionMs, durationMs;

    /**
     * @param code     -1 played (to the end or stopped), 0 closed before it started, 1 failed
     * @param position -1 when MX gave none, which it does when the file played to its end
     */
    MxResult(int code, String endBy, int position, int duration, int knownDuration) {
        failed = code == 1;
        finished = code == -1 && ("playback_completion".equals(endBy) || (endBy == null && position < 0));
        durationMs = duration > 0 ? duration : knownDuration;
        positionMs = finished ? durationMs : Math.max(0, position);
    }

    /** Whether there is a place to save: not when it never started, failed, or told nothing. */
    boolean hasPlace(int code, int position) {
        return code == -1 && (finished || position >= 0) && durationMs > 0;
    }
}
