package com.davidho.mediaexplorer;

import java.io.UnsupportedEncodingException;
import java.net.URLEncoder;
import java.util.Locale;
import java.util.regex.Matcher;
import java.util.regex.Pattern;
import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

/** What the home screen widget shows, read from the server's answer, and the links it opens. */
final class WidgetData {
    private WidgetData() {}

    /** The page's "Surprise me": it draws one thing itself and offers to play it. */
    static final String SURPRISE = "#/surprise";

    /** A work's code at the front of its name: left out, as the page's titles lead without it. */
    private static final Pattern CODE = Pattern.compile("^\\[?(?:RJ|VJ|BJ)\\d{5,8}\\]?[\\s_-]+(.+)$", Pattern.CASE_INSENSITIVE);

    static final class Item {
        String title = "", file = "", path = "", thumb = "", link = "";
        long leftMs;
        int percent;
        boolean offline;
    }

    /** The first of GET /api/continue that Home would show too; null when nothing is in progress. */
    static Item first(String json) throws JSONException {
        JSONArray list = new JSONArray(json);
        for (int i = 0; i < list.length(); i++) {
            JSONObject c = list.getJSONObject(i), e = c.getJSONObject("entry");
            if (e.optBoolean("blocked")) continue;
            Item it = new Item();
            it.title = c.optString("folderName");
            Matcher m = CODE.matcher(it.title);
            if (m.matches()) it.title = m.group(1);
            it.file = e.optString("label", e.optString("name"));
            it.path = e.optString("path");
            it.thumb = e.optString("thumb");
            it.offline = e.optBoolean("offline");
            it.link = link(c.optString("folder"));
            long pos = c.optLong("positionMs"), dur = c.optLong("durationMs");
            it.leftMs = Math.max(0, dur - pos);
            it.percent = dur > 0 ? (int) Math.max(0, Math.min(100, pos * 100 / dur)) : 0;
            return it;
        }
        return null;
    }

    /** The page's address of a folder, as its Home opens one: a work's page, or a root itself. */
    static String link(String folder) {
        StringBuilder out = new StringBuilder(folder.contains("/") ? "#/i/" : "#/b/");
        String[] names = folder.split("/");
        for (int i = 0; i < names.length; i++) {
            try {
                if (i > 0) out.append('/');
                out.append(URLEncoder.encode(names[i], "UTF-8").replace("+", "%20"));
            } catch (UnsupportedEncodingException e) {
                throw new AssertionError(e);
            }
        }
        return out.toString();
    }

    /** Whose SFW setting was read: this server and this sign-in (the cookie itself is not kept). */
    static String owner(String server, String cookie) {
        return server == null || cookie == null ? null : server + " " + Integer.toHexString(cookie.hashCode());
    }

    /** Whether the setting read for readFor speaks for now; while it does not, titles and covers stay hidden. */
    static boolean known(String readFor, String now) {
        return now != null && now.equals(readFor);
    }

    static boolean hidden(boolean sfw, String readFor, String now) {
        return sfw || !known(readFor, now);
    }

    /** True for what may be added to the server's address: a place in the page, nothing else. */
    static boolean isLink(String s) {
        return s != null && s.startsWith("#/");
    }

    static String time(long ms) {
        long s = ms / 1000;
        return s >= 3600 ? String.format(Locale.ROOT, "%d:%02d:%02d", s / 3600, s / 60 % 60, s % 60)
            : String.format(Locale.ROOT, "%d:%02d", s / 60, s % 60);
    }
}
