package com.davidho.mediaexplorer;

import java.nio.charset.StandardCharsets;
import java.security.MessageDigest;
import java.security.NoSuchAlgorithmException;
import java.util.Locale;
import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

/**
 * A work to keep on the phone, made from GET /api/offline/manifest. Files get names of the app's own:
 * the server's may hold characters or lengths the phone's storage refuses. A file that changed on the
 * server gets a new name, so what is unchanged is not fetched twice.
 */
final class KeepList {
    private KeepList() {}

    static final long SPARE = 200L << 20; // never fill the phone to the last byte

    /** The index kept beside the files: the manifest with a "local" name for everything to fetch. */
    static JSONObject work(String path, JSONObject m) throws JSONException {
        JSONArray from = m.getJSONArray("files"), files = new JSONArray();
        long total = 0;
        for (int i = 0; i < from.length(); i++) {
            JSONObject f = from.getJSONObject(i);
            String url = f.optString("url"), kind = f.optString("kind");
            if (!url.startsWith("/") || !("audio".equals(kind) || "video".equals(kind))) continue;
            String local = key(f.optString("path") + "|" + f.optLong("size") + "|" + f.optLong("mtime")) + ending(f.optString("name"));
            JSONArray subs = new JSONArray(), had = f.optJSONArray("subs");
            for (int k = 0; had != null && k < had.length(); k++) {
                JSONObject s = had.getJSONObject(k);
                if (!s.optString("url").startsWith("/")) continue;
                subs.put(new JSONObject().put("id", "o" + k).put("label", s.optString("label")).put("lang", s.optString("lang"))
                    .put("from", s.optString("url")).put("local", local + "." + k + ".vtt").put("offset", s.optLong("offsetMs")));
            }
            files.put(new JSONObject().put("path", f.optString("path")).put("name", f.optString("name")).put("size", f.optLong("size"))
                .put("durationMs", f.optLong("durationMs")).put("kind", kind).put("from", url).put("local", local).put("subs", subs));
            total += f.optLong("size");
        }
        if (files.length() == 0) throw new JSONException("nothing to keep");
        return new JSONObject().put("path", path).put("title", m.optString("title")).put("code", m.optString("code"))
            .put("version", m.optString("version")).put("coverFrom", m.optString("cover")).put("size", total).put("files", files);
    }

    /** A folder or file name made from any text. */
    static String key(String text) {
        try {
            byte[] sum = MessageDigest.getInstance("SHA-256").digest(text.getBytes(StandardCharsets.UTF_8));
            StringBuilder out = new StringBuilder();
            for (int i = 0; i < 10; i++) out.append(String.format(Locale.ROOT, "%02x", sum[i] & 0xff));
            return out.toString();
        } catch (NoSuchAlgorithmException e) {
            throw new AssertionError(e);
        }
    }

    private static String ending(String name) {
        int dot = name.lastIndexOf('.');
        String e = dot < 0 ? "" : name.substring(dot + 1).toLowerCase(Locale.ROOT);
        return e.matches("[a-z0-9]{1,5}") ? "." + e : "";
    }

    /** Where to go on from in a partly fetched file; a part longer than the file is wrong. */
    static long resume(long part, long size) {
        return part > 0 && part < size ? part : 0;
    }

    static boolean fits(long free, long needed) {
        return free - SPARE >= needed;
    }
}
