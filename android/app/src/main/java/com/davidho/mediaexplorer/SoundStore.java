package com.davidho.mediaexplorer;

import android.content.Context;
import android.content.SharedPreferences;
import org.json.JSONException;
import org.json.JSONObject;

/**
 * The sound settings as the phone holds them: a copy that is there at once and without the server,
 * brought up to date from it, and each changed part sent back.
 */
final class SoundStore {
    private final SharedPreferences prefs;
    private final Api api; // null: no server (playing what is kept on the phone)
    private final Runnable changed;
    JSONObject raw;
    SoundSettings now;

    SoundStore(Context c, Api api, Runnable changed) {
        prefs = c.getSharedPreferences("app", Context.MODE_PRIVATE);
        this.api = api;
        this.changed = changed;
        try {
            raw = new JSONObject(prefs.getString("sound", "{}"));
        } catch (JSONException e) {
            raw = new JSONObject();
        }
        now = SoundSettings.of(raw);
    }

    private void take(JSONObject o) {
        raw = o;
        now = SoundSettings.of(o);
        prefs.edit().putString("sound", o.toString()).apply();
        changed.run();
    }

    private static JSONObject parts(String reply) {
        try {
            return reply == null ? null : new JSONObject(reply).optJSONObject("sound");
        } catch (JSONException e) {
            return null;
        }
    }

    void refresh() {
        if (api != null) api.later("GET", "/api/sound", null, text -> {
            JSONObject o = parts(text);
            if (o != null) take(o);
        });
    }

    /** While a slider moves: heard at once, sent only when it is let go. */
    void preview(String part, String key, Object value) {
        take(SoundSettings.with(raw, part, key, value));
    }

    /** Sets a part, or one value inside it (key not null), here and on the server. */
    void set(String part, String key, Object value) {
        take(SoundSettings.with(raw, part, key, value));
        if (api == null) return;
        // The server replaces whole parts, so a value inside one goes on top of what it holds now:
        // profiles made on another device meanwhile stay.
        api.later("GET", "/api/sound", null, text -> {
            JSONObject theirs = parts(text);
            if (theirs == null) return;
            JSONObject merged = SoundSettings.with(theirs, part, key, value);
            try {
                api.later("PUT", "/api/sound", new JSONObject().put(part, merged.opt(part)).toString(), reply -> {
                    JSONObject o = parts(reply);
                    if (o != null) take(o);
                });
            } catch (JSONException ignored) { }
        });
    }
}
