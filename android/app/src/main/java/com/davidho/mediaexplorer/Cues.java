package com.davidho.mediaexplorer;

import java.util.ArrayList;
import java.util.List;
import java.util.regex.Matcher;
import java.util.regex.Pattern;
import org.json.JSONArray;
import org.json.JSONObject;

/** The lines of a WebVTT file, which one shows when, and which track to show without being asked. */
final class Cues {
    private static final Pattern TIMES = Pattern.compile("((?:\\d+:)?\\d\\d:\\d\\d[.,]\\d{3})\\s*-->\\s*((?:\\d+:)?\\d\\d:\\d\\d[.,]\\d{3})");

    private final List<long[]> times = new ArrayList<>(); // {from, to} in ms, by from
    private final List<String> texts = new ArrayList<>();

    static Cues parse(String vtt) {
        Cues out = new Cues();
        if (vtt == null) return out;
        String[] lines = vtt.split("\r?\n");
        for (int i = 0; i < lines.length; i++) {
            Matcher m = TIMES.matcher(lines[i]);
            if (!m.find()) continue;
            StringBuilder text = new StringBuilder();
            while (i + 1 < lines.length && !lines[i + 1].trim().isEmpty()) {
                String line = lines[++i].replaceAll("<[^>]*>", "").replace("&lt;", "<").replace("&gt;", ">").replace("&nbsp;", " ").replace("&amp;", "&");
                if (text.length() > 0) text.append('\n');
                text.append(line);
            }
            long from = ms(m.group(1)), to = ms(m.group(2));
            int at = out.times.size();
            while (at > 0 && out.times.get(at - 1)[0] > from) at--;
            out.times.add(at, new long[]{from, to});
            out.texts.add(at, text.toString());
        }
        return out;
    }

    private static long ms(String t) {
        String[] p = t.replace(',', '.').split(":");
        double s = 0;
        for (String part : p) s = s * 60 + Double.parseDouble(part);
        return Math.round(s * 1000);
    }

    boolean isEmpty() {
        return texts.isEmpty();
    }

    /** What shows at a time, "" for nothing. */
    String at(long t) {
        StringBuilder out = new StringBuilder();
        for (int i = 0; i < times.size() && times.get(i)[0] <= t; i++) {
            if (t >= times.get(i)[1]) continue;
            if (out.length() > 0) out.append('\n');
            out.append(texts.get(i));
        }
        return out.toString();
    }

    /** The line that comes after the last one begun. */
    String next(long t) {
        for (int i = 0; i < times.size(); i++) if (times.get(i)[0] > t) return texts.get(i);
        return "";
    }

    /** Like the page's pickTrack: the track to show for the remembered wish, or null. */
    static JSONObject pick(JSONArray tracks, String pref) {
        if (tracks == null || "off".equals(pref)) return null;
        boolean named = pref != null && !pref.isEmpty() && !"on".equals(pref);
        if (named) {
            JSONObject exact = first(tracks, t -> t.optString("lang").equals(pref) && !t.optBoolean("forced"));
            if (exact == null) exact = first(tracks, t -> t.optString("lang").equals(pref));
            if (exact == null) exact = first(tracks, t -> base(t.optString("lang")).equals(base(pref)) && !t.optBoolean("forced"));
            if (exact != null) return exact;
        }
        if ("on".equals(pref)) {
            JSONObject t = first(tracks, x -> !x.optBoolean("forced"));
            return t != null ? t : tracks.optJSONObject(0);
        }
        JSONObject t = first(tracks, x -> x.optBoolean("default"));
        return t != null ? t : first(tracks, x -> x.optBoolean("forced"));
    }

    private static String base(String lang) {
        return lang.split("[-_]", 2)[0];
    }

    private static JSONObject first(JSONArray a, java.util.function.Predicate<JSONObject> is) {
        for (int i = 0; i < a.length(); i++) {
            JSONObject o = a.optJSONObject(i);
            if (o != null && is.test(o)) return o;
        }
        return null;
    }

    /** A track's address with a translation put in, as the page's cueURL. */
    static String url(String url, String show, String lang) {
        if ("original".equals(show)) return url;
        return url + (url.contains("?") ? "&" : "?") + "lang=" + lang + "&show=" + show;
    }
}
