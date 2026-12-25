package com.davidho.mediaexplorer;

import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

/** The playing file's bookmarks, kept on the server (/api/bookmarks). */
final class Bookmarks {
    static final class Mark {
        final long id, atMs;
        final String note;

        Mark(long id, long atMs, String note) {
            this.id = id;
            this.atMs = atMs;
            this.note = note;
        }
    }

    private final Api api;
    private final Runnable changed;
    private String path = "";
    Mark[] list = new Mark[0]; // by time

    Bookmarks(Api api, Runnable changed) {
        this.api = api;
        this.changed = changed;
    }

    /** Another file plays, or the list may have changed. */
    void file(String p) {
        if (!p.equals(path)) {
            path = p;
            list = new Mark[0];
            changed.run();
        }
        api.later("GET", "/api/bookmarks?path=" + Api.query(p), null, text -> {
            if (text == null || !p.equals(path)) return;
            try {
                JSONArray a = new JSONObject(text).getJSONArray("bookmarks");
                Mark[] got = new Mark[a.length()];
                for (int i = 0; i < got.length; i++) {
                    JSONObject o = a.getJSONObject(i);
                    got[i] = new Mark(o.getLong("id"), o.getLong("atMs"), o.optString("note"));
                }
                list = got;
                changed.run();
            } catch (JSONException ignored) { }
        });
    }

    interface Saved {
        void saved(long id); // -1: it did not work
    }

    void add(long atMs, Saved done) {
        String p = path, body;
        try {
            body = new JSONObject().put("path", p).put("atMs", atMs).put("note", "").toString();
        } catch (JSONException e) {
            return;
        }
        api.later("POST", "/api/bookmarks", body, text -> {
            long id = -1;
            try {
                if (text != null) id = new JSONObject(text).getLong("id");
            } catch (JSONException ignored) { }
            done.saved(id);
            if (id >= 0 && p.equals(path)) file(p);
        });
    }

    void delete(long id) {
        api.later("DELETE", "/api/bookmarks/" + id, null, text -> file(path));
    }
}
