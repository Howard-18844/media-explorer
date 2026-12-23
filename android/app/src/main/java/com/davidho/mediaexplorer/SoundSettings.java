package com.davidho.mediaexplorer;

import java.util.Arrays;
import java.util.List;
import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

/**
 * The sound settings of a user, the same JSON object the web page keeps (web/src/lib/soundSettings.ts).
 * Every part may be missing or wrong; then its default is used.
 */
final class SoundSettings {
    static final double[] EQ_HZ = {31, 62, 125, 250, 500, 1000, 2000, 4000, 8000, 16000};
    static final double[] HEARING_HZ = {500, 1000, 2000, 4000, 8000};
    static final List<String> PRESETS = Arrays.asList("flat", "voice", "whisper", "soft", "close", "bass", "treble", "music", "night", "custom");
    private static final double[][] GAINS = {
        {0, 0, 0, 0, 0, 0, 0, 0, 0, 0},
        {-8, -6, -4, -1, 1, 3, 4, 3, 0, -2},
        {-10, -8, -6, -3, 0, 2, 4, 5, 4, 2},
        {0, 0, 0, 1, 1, 0, -2, -5, -7, -8},
        {2, 3, 4, 3, 1, 0, 1, 2, 1, 0},
        {6, 5, 4, 2, 0, 0, 0, 0, 0, 0},
        {0, 0, 0, 0, 0, 1, 2, 4, 5, 5},
        {4, 3, 1, 0, -1, -1, 0, 2, 3, 4},
        {-10, -8, -5, -2, 0, 1, 1, -1, -3, -5},
    };

    /** A hearing profile; an ear's threshold is NaN where none was measured. */
    static final class Profile {
        double[] left = none(), right = none();
        double centreDb, strength = 100, limitDb = 6;
        Double quietDb, loudDb;

        static double[] none() {
            double[] d = new double[HEARING_HZ.length];
            Arrays.fill(d, Double.NaN);
            return d;
        }
    }

    int skipBack = 10, skipForward = 10;
    double volumeCap = 1, balanceDb, adjustDb;
    boolean eqOn = true, matchOn, hearingOn = true;
    String preset = "flat";
    final double[] custom = new double[EQ_HZ.length];
    double subSize = 1, subBack = 0.62, subPos = 7;
    String subColor = "#ffffff";
    Profile profile; // the one in use, or null

    private static double num(JSONObject o, String key, double lo, double hi, double def) {
        Object v = o.opt(key);
        if (!(v instanceof Number)) return def;
        double d = ((Number) v).doubleValue();
        return Double.isNaN(d) || Double.isInfinite(d) ? def : Math.max(lo, Math.min(hi, d));
    }

    private static boolean bool(JSONObject o, String key, boolean def) {
        Object v = o.opt(key);
        return v instanceof Boolean ? (Boolean) v : def;
    }

    private static JSONObject obj(JSONObject o, String key) {
        JSONObject v = o.optJSONObject(key);
        return v == null ? new JSONObject() : v;
    }

    static SoundSettings of(JSONObject r) {
        SoundSettings s = new SoundSettings();
        if (r == null) return s;
        JSONObject skip = obj(r, "skip"), eq = obj(r, "eq"), subs = obj(r, "subs"), match = obj(r, "match"), hearing = obj(r, "hearing");
        s.skipBack = (int) Math.round(num(skip, "back", 1, 600, 10));
        s.skipForward = (int) Math.round(num(skip, "forward", 1, 600, 10));
        s.volumeCap = num(r, "volumeCap", 0.1, 1, 1);
        s.balanceDb = num(r, "balanceDb", -12, 12, 0);
        s.eqOn = bool(eq, "on", true);
        s.preset = PRESETS.contains(eq.optString("preset")) ? eq.optString("preset") : "flat";
        JSONArray custom = eq.optJSONArray("custom");
        for (int i = 0; custom != null && i < s.custom.length; i++) {
            Object v = custom.opt(i);
            if (v instanceof Number) s.custom[i] = Math.max(-12, Math.min(12, ((Number) v).doubleValue()));
        }
        s.subSize = num(subs, "size", 0.6, 2, 1);
        s.subBack = num(subs, "back", 0, 1, 0.62);
        s.subPos = num(subs, "pos", 0, 88, 7);
        if (subs.optString("color").matches("#[0-9a-fA-F]{6}")) s.subColor = subs.optString("color");
        s.matchOn = bool(match, "on", false);
        s.adjustDb = num(match, "adjustDb", -12, 12, 0);
        s.hearingOn = bool(hearing, "on", true);
        JSONArray list = hearing.optJSONArray("profiles");
        String active = hearing.optString("active");
        for (int i = 0; list != null && i < list.length(); i++) {
            JSONObject p = list.optJSONObject(i);
            if (p == null || active.isEmpty() || !active.equals(p.optString("id"))) continue;
            s.profile = profile(p);
            break;
        }
        return s;
    }

    private static Profile profile(JSONObject o) {
        Profile p = new Profile();
        JSONObject l = obj(o, "left"), r = obj(o, "right");
        for (int i = 0; i < HEARING_HZ.length; i++) {
            String hz = String.valueOf((int) HEARING_HZ[i]);
            p.left[i] = num(l, hz, -120, 0, Double.NaN);
            p.right[i] = num(r, hz, -120, 0, Double.NaN);
        }
        p.centreDb = num(o, "centreDb", -10, 10, 0);
        p.strength = num(o, "strength", 0, 100, 100);
        p.limitDb = num(o, "limitDb", 0, 10, 6);
        double quiet = num(o, "quietDb", -70, -5, Double.NaN), loud = num(o, "loudDb", -70, -5, Double.NaN);
        if (!Double.isNaN(quiet) && !Double.isNaN(loud) && loud > quiet) {
            p.quietDb = quiet;
            p.loudDb = loud;
        }
        return p;
    }

    /** The ten equaliser gains in use. */
    double[] eqGains() {
        if (!eqOn) return GAINS[0].clone();
        return "custom".equals(preset) ? custom.clone() : GAINS[PRESETS.indexOf(preset)].clone();
    }

    /** Puts one part into the raw object, the way it is sent to the server. */
    static JSONObject with(JSONObject raw, String part, String key, Object value) {
        try {
            JSONObject o = new JSONObject(raw == null ? "{}" : raw.toString());
            if (key == null) o.put(part, value);
            else {
                JSONObject p = o.optJSONObject(part);
                if (p == null) o.put(part, p = new JSONObject());
                p.put(key, value);
            }
            return o;
        } catch (JSONException e) {
            return raw;
        }
    }
}
