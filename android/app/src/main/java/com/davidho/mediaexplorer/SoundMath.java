package com.davidho.mediaexplorer;

import java.util.Arrays;

/**
 * What the sound settings do to the sound, as plain numbers: a port of web/src/lib/soundMath.ts, with
 * the same order (hearing filters and gain per ear, equaliser, then one gain for both) and numbers.
 */
final class SoundMath {
    private SoundMath() {}

    static final double BAND_Q = 0.9;
    private static final double FIT_MAX = 24, PLAIN_TARGET = -20;

    /** Gains in dB; see the web file for what each is. */
    static final class Chain {
        double[] left = new double[SoundSettings.HEARING_HZ.length], right = new double[SoundSettings.HEARING_HZ.length];
        double[] eq = new double[SoundSettings.EQ_HZ.length];
        double leftDb, rightDb, preDb, matchDb;

        boolean neutral() {
            for (double[] a : new double[][]{left, right, eq, {leftDb, rightDb, preDb, matchDb}})
                for (double v : a) if (v != 0) return false;
            return true;
        }
    }

    static double toGain(double db) {
        return Math.pow(10, db / 20);
    }

    private static double zero(double v) {
        return Math.abs(v) < 0.005 ? 0 : v;
    }

    /** One peaking filter of the Web Audio specification as {b0, b1, b2, a1, a2}, a0 made 1. */
    static void peaking(double hz, double q, double gainDb, double rate, double[] out, int at) {
        double a = Math.pow(10, gainDb / 40), w0 = 2 * Math.PI * hz / rate, al = Math.sin(w0) / (2 * q), c = Math.cos(w0);
        double a0 = 1 + al / a;
        out[at] = (1 + al * a) / a0;
        out[at + 1] = -2 * c / a0;
        out[at + 2] = (1 - al * a) / a0;
        out[at + 3] = -2 * c / a0;
        out[at + 4] = (1 - al / a) / a0;
    }

    /** What one peaking filter does at f. */
    static double peakingDb(double f, double hz, double q, double gainDb, double rate) {
        if (gainDb == 0) return 0;
        double[] k = new double[5];
        peaking(hz, q, gainDb, rate, k, 0);
        double w = 2 * Math.PI * f / rate;
        return 10 * Math.log10(power(w, k[0], k[1], k[2]) / power(w, 1, k[3], k[4]));
    }

    private static double power(double w, double b0, double b1, double b2) {
        double re = b0 + b1 * Math.cos(w) + b2 * Math.cos(2 * w), im = b1 * Math.sin(w) + b2 * Math.sin(2 * w);
        return re * re + im * im;
    }

    /** A filter too close to the top of what the sample rate can carry is left out. */
    static boolean usable(double hz, double rate) {
        return hz < rate * 0.45;
    }

    static double bandsDb(double f, double[] hz, double[] gains, double rate) {
        double sum = 0;
        for (int i = 0; i < hz.length; i++) if (usable(hz[i], rate)) sum += peakingDb(f, hz[i], BAND_Q, gains[i], rate);
        return sum;
    }

    /** Filter gains whose sum is what is wanted at each filter's own frequency. */
    static double[] fitBands(double[] hz, double[] want, double rate) {
        double[] g = want.clone();
        boolean any = false;
        for (double w : want) any |= w != 0;
        for (int n = 0; any && n < 40; n++)
            for (int i = 0; i < hz.length; i++) g[i] = Math.max(-FIT_MAX, Math.min(FIT_MAX, g[i] + 0.7 * (want[i] - bandsDb(hz[i], hz, g, rate))));
        for (int i = 0; i < g.length; i++) g[i] = zero(g[i]);
        return g;
    }

    /** How far each ear is turned down per hearing frequency: {left, right}. */
    static double[][] earCuts(SoundSettings.Profile p) {
        int n = SoundSettings.HEARING_HZ.length, known = 0;
        double sum = 0;
        double[] diff = new double[n];
        for (int i = 0; i < n; i++) {
            diff[i] = p.right[i] - p.left[i]; // NaN when an ear is missing
            if (!Double.isNaN(diff[i])) {
                known++;
                sum += diff[i];
            }
        }
        double mean = known > 1 ? sum / known : 0;
        double[][] out = new double[2][n];
        for (int i = 0; i < n; i++) {
            double toRight = p.centreDb + (Double.isNaN(diff[i]) || known < 2 ? 0 : 0.5 * (diff[i] - mean));
            out[0][i] = Math.min(p.limitDb, Math.max(0, toRight)) * p.strength / 100;
            out[1][i] = Math.min(p.limitDb, Math.max(0, -toRight)) * p.strength / 100;
        }
        return out;
    }

    static double matchTarget(SoundSettings s) {
        SoundSettings.Profile p = s.hearingOn ? s.profile : null;
        if (p == null || p.quietDb == null || p.loudDb == null) return PLAIN_TARGET + s.adjustDb;
        double t = p.quietDb + 0.6 * (p.loudDb - p.quietDb) + s.adjustDb;
        return Math.max(p.quietDb, Math.min(p.loudDb, t));
    }

    /** How far to turn a work down (never up); lufs is null when the work is not measured. */
    static double matchFor(SoundSettings s, Double lufs) {
        if (!s.matchOn || lufs == null) return 0;
        return zero(Math.max(-40, Math.min(0, matchTarget(s) - lufs)));
    }

    static Chain chainFor(SoundSettings s, Double lufs, double rate) {
        Chain c = new Chain();
        c.leftDb = -Math.max(0, s.balanceDb);
        c.rightDb = Math.min(0, s.balanceDb);
        if (s.hearingOn && s.profile != null) {
            double[][] cuts = earCuts(s.profile);
            // What an ear is turned down at every frequency is a plain gain; the filters do the rest.
            for (int ear = 0; ear < 2; ear++) {
                double all = Arrays.stream(cuts[ear]).min().getAsDouble();
                double[] want = new double[cuts[ear].length];
                for (int i = 0; i < want.length; i++) want[i] = all - cuts[ear][i];
                double[] fit = fitBands(SoundSettings.HEARING_HZ, want, rate);
                if (ear == 0) {
                    c.left = fit;
                    c.leftDb -= all;
                } else {
                    c.right = fit;
                    c.rightDb -= all;
                }
            }
        }
        c.leftDb = zero(c.leftDb);
        c.rightDb = zero(c.rightDb);
        c.eq = fitBands(SoundSettings.EQ_HZ, s.eqGains(), rate);
        // Judged without the balance: turning one side down is no reason to turn both up.
        double top = 0;
        for (int i = 0; i <= 120; i++) {
            double f = 20 * Math.pow(1000, i / 120.0);
            if (f >= rate / 2) continue;
            top = Math.max(top, bandsDb(f, SoundSettings.EQ_HZ, c.eq, rate)
                + Math.max(bandsDb(f, SoundSettings.HEARING_HZ, c.left, rate), bandsDb(f, SoundSettings.HEARING_HZ, c.right, rate)));
        }
        c.preDb = zero(-top);
        c.matchDb = matchFor(s, lufs);
        return c;
    }

    /** What a chain does to one ear (0 left, 1 right) at a frequency. */
    static double earDb(Chain c, int ear, double f, double rate) {
        return bandsDb(f, SoundSettings.HEARING_HZ, ear == 0 ? c.left : c.right, rate) + (ear == 0 ? c.leftDb : c.rightDb)
            + bandsDb(f, SoundSettings.EQ_HZ, c.eq, rate) + c.preDb + c.matchDb;
    }
}
