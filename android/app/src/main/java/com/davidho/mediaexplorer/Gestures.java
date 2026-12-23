package com.davidho.mediaexplorer;

import android.os.Handler;
import android.os.Looper;
import android.view.MotionEvent;

/** The page's touch gestures (web/src/lib/gestures.ts) for the phone's own player. */
final class Gestures {
    interface Host {
        long position();
        long duration();
        boolean canSeek();
        float volume();
        float brightness();
        boolean locked();
        void scrub(long ms);       // while the finger moves
        void seek(long ms);        // when it is lifted
        void seekBy(long ms);
        default long skipMs(boolean forward) { return 10_000; } // a double tap
        void setVolume(float v);
        void setBrightness(float v);
        void setZoom(float scale, float x, float y);
        void tap();
        void togglePlay();
        void fast(boolean on);
        void hud(String text, boolean linger);
        String seconds(int n);
    }

    static final float MAX_ZOOM = 5;
    private static final int DOUBLE_MS = 280, HOLD_MS = 500;

    private enum Mode { NONE, SEEK, VOLUME, BRIGHTNESS, PAN, PINCH, HOLD, DEAD }

    private final Host host;
    private final float slop;
    private final Handler handler = new Handler(Looper.getMainLooper());
    private Mode mode = Mode.NONE;
    private float startX, startY, from, w, h;
    private long fromMs, targetMs;
    private float scale = 1, panX, panY, scale0, panX0, panY0, gap0, midX0, midY0;
    private long lastTap;
    private int skipped;
    private final Runnable single, hold;

    Gestures(Host host, float density) {
        this.host = host;
        slop = 14 * density;
        single = () -> {
            lastTap = 0;
            host.tap();
        };
        hold = () -> {
            if (mode != Mode.NONE || !host.canSeek()) return;
            mode = Mode.HOLD;
            host.fast(true);
            host.hud("2×", false);
        };
    }

    /** A swipe across the whole picture moves this far; long films get more. */
    static long swipeSpan(long durationMs) {
        return Math.max(90_000, Math.min(600_000, durationMs / 12));
    }

    static float clamp(float v, float lo, float hi) {
        return Math.max(lo, Math.min(hi, v));
    }

    static String time(long ms) {
        long s = Math.max(0, ms) / 1000;
        return s >= 3600 ? String.format(java.util.Locale.ROOT, "%d:%02d:%02d", s / 3600, s / 60 % 60, s % 60)
            : String.format(java.util.Locale.ROOT, "%d:%02d", s / 60, s % 60);
    }

    void resetZoom() {
        scale = 1;
        panX = panY = 0;
        host.setZoom(1, 0, 0);
    }

    void destroy() {
        handler.removeCallbacksAndMessages(null);
    }

    boolean touch(MotionEvent e, int width, int height) {
        w = Math.max(1, width);
        h = Math.max(1, height);
        switch (e.getActionMasked()) {
            case MotionEvent.ACTION_DOWN:
                startX = e.getX();
                startY = e.getY();
                mode = host.locked() ? Mode.DEAD : Mode.NONE;
                handler.removeCallbacks(hold);
                if (mode == Mode.NONE) handler.postDelayed(hold, HOLD_MS);
                break;
            case MotionEvent.ACTION_POINTER_DOWN:
                handler.removeCallbacks(hold);
                if (e.getPointerCount() == 2 && (mode == Mode.NONE || mode == Mode.PAN)) {
                    mode = Mode.PINCH;
                    remember();
                    gap0 = gap(e);
                    midX0 = (e.getX(0) + e.getX(1)) / 2;
                    midY0 = (e.getY(0) + e.getY(1)) / 2;
                }
                break;
            case MotionEvent.ACTION_MOVE:
                move(e);
                break;
            case MotionEvent.ACTION_POINTER_UP:
                // The finger left behind must not start a swipe, nor make another one jump.
                end(false);
                mode = Mode.DEAD;
                break;
            case MotionEvent.ACTION_UP:
                boolean still = Math.hypot(e.getX() - startX, e.getY() - startY) < slop;
                if (mode == Mode.NONE) tapped(e.getX(), e.getEventTime());
                else if (mode == Mode.DEAD && host.locked() && still) host.tap();
                end(true);
                break;
            case MotionEvent.ACTION_CANCEL:
                end(false);
                break;
            default:
        }
        return true;
    }

    private void end(boolean commit) {
        handler.removeCallbacks(hold);
        Mode was = mode;
        mode = Mode.NONE;
        if (was == Mode.HOLD) host.fast(false);
        if (was == Mode.SEEK) {
            if (commit) host.seek(targetMs);
            else host.seek(fromMs);
        }
        if (was != Mode.NONE && was != Mode.DEAD) host.hud(null, true);
    }

    private void move(MotionEvent e) {
        if (mode == Mode.DEAD || mode == Mode.HOLD) return;
        if (mode == Mode.PINCH) {
            if (e.getPointerCount() < 2) return;
            float s = clamp(scale0 * gap(e) / gap0, 1, MAX_ZOOM), k = s / scale0, cx = w / 2, cy = h / 2;
            float mx = (e.getX(0) + e.getX(1)) / 2, my = (e.getY(0) + e.getY(1)) / 2;
            zoom(s, mx - cx - (midX0 - cx - panX0) * k, my - cy - (midY0 - cy - panY0) * k);
            host.hud(Math.round(s * 100) + " %", false);
            return;
        }
        float dx = e.getX() - startX, dy = e.getY() - startY;
        if (mode == Mode.NONE) {
            if (Math.hypot(dx, dy) < slop) return;
            handler.removeCallbacks(hold);
            remember();
            if (scale > 1) mode = Mode.PAN;
            else if (Math.abs(dx) > Math.abs(dy)) {
                if (!host.canSeek()) {
                    mode = Mode.DEAD;
                    return;
                }
                mode = Mode.SEEK;
                fromMs = targetMs = host.position();
            } else {
                // Swipes from the very top or bottom are the phone's own.
                if (startY < h * 0.06f || h - startY < h * 0.06f) {
                    mode = Mode.DEAD;
                    return;
                }
                mode = startX > w / 2 ? Mode.VOLUME : Mode.BRIGHTNESS;
                from = mode == Mode.VOLUME ? host.volume() : host.brightness();
            }
        }
        if (mode == Mode.PAN) zoom(scale, panX0 + dx, panY0 + dy);
        else if (mode == Mode.SEEK) {
            targetMs = Math.max(0, Math.min(Math.max(0, host.duration() - 1000), fromMs + (long) (dx / w * swipeSpan(host.duration()))));
            long d = targetMs - fromMs;
            host.scrub(targetMs);
            host.hud(time(targetMs) + "  [" + (d < 0 ? "−" : "+") + time(Math.abs(d)) + "]", false);
        } else {
            float v = clamp(from - dy / (h * 0.7f), 0, 1);
            if (mode == Mode.VOLUME) host.setVolume(v);
            else host.setBrightness(v);
            host.hud((mode == Mode.VOLUME ? "♪ " : "☀ ") + Math.round(v * 100) + " %", false);
        }
    }

    private void tapped(float x, long now) {
        handler.removeCallbacks(single);
        if (lastTap > 0 && now - lastTap < DOUBLE_MS) {
            boolean left = x < w / 3, right = x > w * 2 / 3;
            if ((!left && !right) || !host.canSeek()) {
                lastTap = 0;
                host.togglePlay();
                return;
            }
            lastTap = now; // further taps keep adding up on the same side
            int d = (int) (left ? -host.skipMs(false) : host.skipMs(true));
            skipped = Integer.signum(skipped) == Integer.signum(d) ? skipped + d : d;
            host.seekBy(d);
            host.hud((skipped > 0 ? "+" : "−") + host.seconds(Math.abs(skipped) / 1000), true);
            return;
        }
        lastTap = now;
        skipped = 0;
        handler.postDelayed(single, DOUBLE_MS);
    }

    private void remember() {
        scale0 = scale;
        panX0 = panX;
        panY0 = panY;
    }

    /** Never smaller than the picture, never dragged off its edge. */
    private void zoom(float s, float x, float y) {
        scale = s;
        panX = clamp(x, -w * (s - 1) / 2, w * (s - 1) / 2);
        panY = clamp(y, -h * (s - 1) / 2, h * (s - 1) / 2);
        host.setZoom(scale, panX, panY);
    }

    private static float gap(MotionEvent e) {
        return Math.max(1, (float) Math.hypot(e.getX(0) - e.getX(1), e.getY(0) - e.getY(1)));
    }
}
