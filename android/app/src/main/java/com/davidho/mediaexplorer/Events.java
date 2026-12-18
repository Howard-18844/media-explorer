package com.davidho.mediaexplorer;

import android.content.Context;
import android.content.SharedPreferences;
import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

/** What the page still has to hear about. Kept on disk: Android may throw the page away meanwhile. */
final class Events {
    static volatile Runnable listener; // tells the page to take them
    private static final int MAX = 200;

    private Events() {}

    static void post(Context c, JSONObject e) {
        synchronized (Events.class) {
            SharedPreferences p = prefs(c);
            p.edit().putString("events", add(read(p), e).toString()).commit(); // must survive the app being closed right after
        }
        Runnable l = listener;
        if (l != null) l.run();
    }

    static String take(Context c) {
        synchronized (Events.class) {
            SharedPreferences p = prefs(c);
            String q = read(p).toString();
            p.edit().remove("events").commit();
            return q;
        }
    }

    /** A file's newer place replaces the one still waiting, so a page that is asleep does not pile them up. */
    static JSONArray add(JSONArray q, JSONObject e) {
        JSONArray out = new JSONArray();
        boolean place = "video".equals(e.optString("type"));
        for (int i = Math.max(0, q.length() - MAX + 1); i < q.length(); i++) {
            JSONObject o = q.optJSONObject(i);
            if (o == null) continue;
            boolean older = place && "video".equals(o.optString("type")) && !o.optBoolean("closed")
                && o.optString("path").equals(e.optString("path"));
            if (!older) out.put(o);
        }
        return out.put(e);
    }

    private static SharedPreferences prefs(Context c) {
        return c.getSharedPreferences("app", Context.MODE_PRIVATE);
    }

    private static JSONArray read(SharedPreferences p) {
        try {
            return new JSONArray(p.getString("events", "[]"));
        } catch (JSONException e) {
            return new JSONArray();
        }
    }
}
