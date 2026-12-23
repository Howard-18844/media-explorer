package com.davidho.mediaexplorer;

/**
 * The filters of one chain running over stereo frames. A new chain is approached a little per block
 * of samples, so a moved slider makes no click. Nothing is made while sound runs.
 */
final class Filters {
    private static final int BANDS = SoundSettings.HEARING_HZ.length + SoundSettings.EQ_HZ.length;
    private static final int BLOCK = 32;
    private static final double KNEE = 0.97;

    /** What the sound runs towards: coefficients of every band of both ears, and their gains. */
    static final class Target {
        final double[] k = new double[2 * BANDS * 5];
        final double[] gain = new double[2];
        final boolean neutral;

        Target(SoundMath.Chain c, double rate) {
            neutral = c == null || c.neutral();
            for (int ear = 0; ear < 2; ear++) {
                for (int i = 0; i < BANDS; i++) {
                    boolean hearing = i < SoundSettings.HEARING_HZ.length;
                    double hz = hearing ? SoundSettings.HEARING_HZ[i] : SoundSettings.EQ_HZ[i - SoundSettings.HEARING_HZ.length];
                    double db = c == null ? 0 : hearing ? (ear == 0 ? c.left : c.right)[i] : c.eq[i - SoundSettings.HEARING_HZ.length];
                    int at = (ear * BANDS + i) * 5;
                    if (db != 0 && SoundMath.usable(hz, rate)) SoundMath.peaking(hz, SoundMath.BAND_Q, db, rate, k, at);
                    else k[at] = 1; // lets everything through
                }
                gain[ear] = c == null ? 1 : SoundMath.toGain((ear == 0 ? c.leftDb : c.rightDb) + c.preDb + c.matchDb);
            }
        }
    }

    private final double[] k = new double[2 * BANDS * 5];
    private final double[] state = new double[2 * BANDS * 2];
    private final double[] gain = {1, 1};
    private volatile Target target = new Target(null, 48000);
    private double step = 0.03;
    private int left; // frames until the next step towards the target
    private Target reached; // the target the sound is at; another than target while on the way

    Filters() {
        reset(48000);
    }

    /** May be called from any thread. */
    void aim(Target t) {
        target = t;
    }

    /** At the start of a stream the target holds at once. */
    void reset(int rate) {
        Target t = target;
        System.arraycopy(t.k, 0, k, 0, k.length);
        gain[0] = t.gain[0];
        gain[1] = t.gain[1];
        java.util.Arrays.fill(state, 0);
        step = 1 - Math.exp(-BLOCK / (rate * 0.02)); // about 20 ms
        left = 0;
        reached = t;
    }

    /** True when frames may be copied as they are. */
    boolean idle() {
        Target t = target;
        return reached == t && t.neutral;
    }

    private void approach() {
        Target t = target;
        double most = 0;
        for (int i = 0; i < k.length; i++) {
            double d = t.k[i] - k[i];
            most = Math.max(most, Math.abs(d));
            k[i] += d * step;
        }
        for (int i = 0; i < 2; i++) {
            double d = t.gain[i] - gain[i];
            most = Math.max(most, Math.abs(d));
            gain[i] += d * step;
        }
        if (most < 1e-6) {
            System.arraycopy(t.k, 0, k, 0, k.length);
            gain[0] = t.gain[0];
            gain[1] = t.gain[1];
            reached = t;
        }
    }

    /** One stereo frame, full scale 1. */
    void frame(double[] io) {
        if (reached != target && left-- <= 0) {
            approach();
            left = BLOCK - 1;
        }
        for (int ear = 0; ear < 2; ear++) {
            double x = io[ear];
            for (int i = 0; i < BANDS; i++) {
                int c = (ear * BANDS + i) * 5, s = (ear * BANDS + i) * 2;
                double y = k[c] * x + state[s];
                state[s] = k[c + 1] * x - k[c + 3] * y + state[s + 1];
                state[s + 1] = k[c + 2] * x - k[c + 4] * y;
                x = y;
            }
            io[ear] = limit(x * gain[ear]);
        }
    }

    /** The rare peak a filter's ringing puts over full scale is rounded off instead of cut. */
    static double limit(double x) {
        double a = Math.abs(x);
        if (a <= KNEE) return x;
        return Math.copySign(KNEE + (1 - KNEE) * Math.tanh((a - KNEE) / (1 - KNEE)), x);
    }
}
