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

    private int changes; // main thread: an answer older than the last change here is not taken

    void refresh() {
        int at = changes;
        if (api != null) api.later("GET", "/api/sound", null, text -> {
            JSONObject o = parts(text);
            if (o != null && at == changes) take(o);
        });
    }

    /** While a slider moves: heard at once, sent only when it is let go. */
    void preview(String part, String key, Object value) {
        changes++;
        take(SoundSettings.with(raw, part, key, value));
    }

    /** Sets a part, or one value inside it (key not null), here and on the server. */
    void set(String part, String key, Object value) {
        preview(part, key, value);
        if (api == null) return;
        int at = changes;
        // Read and written in one go on the one background thread, so two quick changes follow each
        // other. The server replaces whole parts, so a value inside one goes on top of what it holds
        // now: profiles made on another device meanwhile stay.
        Api.IO.execute(() -> {
            try {
                JSONObject theirs = parts(api.call("GET", "/api/sound", null));
                if (theirs == null) return;
                JSONObject merged = SoundSettings.with(theirs, part, key, value);
                JSONObject kept = parts(api.call("PUT", "/api/sound", new JSONObject().put(part, merged.opt(part)).toString()));
                if (kept != null) Api.MAIN.post(() -> {
                    if (at == changes) take(kept);
                });
            } catch (java.io.IOException | JSONException | RuntimeException ignored) { } // the phone's copy stays
        });
    }
}
