package com.davidho.mediaexplorer;

import android.content.Context;
import android.content.SharedPreferences;
import android.graphics.Color;
import android.os.SystemClock;
import androidx.annotation.OptIn;
import androidx.media3.common.text.Cue;
import androidx.media3.common.util.UnstableApi;
import androidx.media3.ui.CaptionStyleCompat;
import androidx.media3.ui.SubtitleView;
import java.util.Collections;
import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

/**
 * The server's subtitle tracks of the file that plays, drawn by the app itself so they can be moved
 * in time, translated and looked at the chosen way without loading the video again.
 */
@OptIn(markerClass = UnstableApi.class)
final class Subtitles {
    static final String[] SHOWS = {"original", "translation", "both"}, LANGS = {"zh-hant", "zh-hans", "en"};
    private static final long STEP_MS = 500, MAX_MS = 600_000;

    private final Api api; // null: files on the phone, no server
    private final SharedPreferences prefs;
    private final Context context;
    private final Runnable changed; // the menu is drawn again
    private final SoundStore store; // holds the look
    JSONArray tracks = new JSONArray();
    JSONObject track; // the one shown, or null
    JSONObject translation; // the state of the chosen language, or null when unknown
    Cues cues = Cues.parse(null);
    private String path = "", wish = "";
    private int load; // counts loads: a late answer for another file is dropped
    private long offset;
    private String shown = "";
    private SubtitleView view;

    Subtitles(Context c, Api api, SoundStore store, Runnable changed) {
        context = c.getApplicationContext();
        prefs = context.getSharedPreferences("app", Context.MODE_PRIVATE);
        this.api = api;
        this.store = store;
        this.changed = changed;
    }

    String show() { return prefs.getString("subShow", "original"); }
    String lang() { return prefs.getString("trLang", "zh-hant"); }
    long offsetMs() { return offset; }
    boolean listed() { return tracks.length() > 0; }
    boolean online() { return api != null; }

    /** The view to draw in; built again with the screen. */
    void draw(SubtitleView v) {
        view = v;
        shown = "";
        style();
    }

    void style() {
        if (view != null) style(view, store.now);
    }

    static void style(SubtitleView v, SoundSettings s) {
        v.setApplyEmbeddedStyles(false);
        v.setStyle(new CaptionStyleCompat(Color.parseColor(s.subColor), Color.argb((int) Math.round(s.subBack * 255), 0, 0, 0), Color.TRANSPARENT,
            CaptionStyleCompat.EDGE_TYPE_OUTLINE, Color.BLACK, null));
        v.setFractionalTextSize((float) (SubtitleView.DEFAULT_TEXT_SIZE_FRACTION * s.subSize));
        v.setBottomPaddingFraction((float) (s.subPos / 100));
    }

    private void clear() {
        cues = Cues.parse(null);
        shown = "";
        if (view != null) view.setCues(Collections.emptyList());
    }

    /**
     * @param item the file in the queue: its url names the server's file, "on" among its subs the
     *             track the page had chosen; a file kept on the phone brings its own tracks
     * @param pref the remembered language, "off", or ""
     */
    void file(JSONObject item, String pref) {
        int mine = ++load;
        path = item.optString("path");
        wish = pref;
        tracks = new JSONArray();
        track = null;
        translation = null;
        clear();
        String url = item.optString("url");
        if (api == null) {
            take(item.optJSONArray("tracks"), item.optJSONArray("subs"));
        } else if (url.startsWith("/api/file/")) {
            api.later("GET", "/api/subtitles/" + url.substring("/api/file/".length()), null, text -> {
                if (mine != load || text == null) return;
                try {
                    take(new JSONArray(text), item.optJSONArray("subs"));
                } catch (JSONException ignored) { }
            });
        }
    }

    private void take(JSONArray list, JSONArray asked) {
        if (list == null) return;
        tracks = list;
        JSONObject on = null;
        for (int i = 0; asked != null && i < asked.length(); i++) {
            JSONObject a = asked.optJSONObject(i);
            if (a == null || !a.optBoolean("on")) continue;
            for (int k = 0; k < list.length(); k++) {
                JSONObject t = list.optJSONObject(k);
                if (t != null && t.optString("url").equals(a.optString("url"))) on = t;
            }
        }
        choose(on != null ? on : Cues.pick(list, wish));
        changed.run();
    }

    /** null: off. */
    void choose(JSONObject t) {
        track = t;
        translation = null;
        offset = t == null ? 0 : t.optLong("offset");
        fetch();
    }

    void shows(String show, String lang) {
        prefs.edit().putString("subShow", show).putString("trLang", lang).apply();
        translation = null;
        fetch();
    }

    private void fetch() {
        int mine = ++load;
        clear();
        if (track == null) return;
        String url = track.optString("url");
        if (api == null) { // a file on the phone
            try {
                cues = Cues.parse(new String(java.nio.file.Files.readAllBytes(new java.io.File(url).toPath()), java.nio.charset.StandardCharsets.UTF_8));
            } catch (java.io.IOException ignored) { }
            return;
        }
        api.later("GET", Cues.url(url, show(), lang()), null, text -> {
            if (mine != load) return;
            cues = Cues.parse(text);
            shown = null;
        });
        if (!"original".equals(show())) state();
    }

    private void state() {
        JSONObject t = track;
        api.later("GET", "/api/subs/translation?path=" + Api.query(path) + "&track=" + Api.query(t.optString("id")) + "&lang=" + lang(), null, text -> {
            if (text == null || t != track) return;
            try {
                translation = new JSONObject(text);
                changed.run();
            } catch (JSONException ignored) { }
        });
    }

    /** Only ever because the button was pressed: it costs the server a translation. */
    void translate() {
        if (api == null || track == null) return;
        try {
            api.later("POST", "/api/subs/translation", new JSONObject().put("path", path).put("track", track.optString("id")).put("lang", lang()).toString(),
                text -> fetch());
        } catch (JSONException ignored) { }
    }

    /** Positive: later. 0 as steps: as written. */
    void move(int steps) {
        if (track == null) return;
        offset = steps == 0 ? 0 : Math.max(-MAX_MS, Math.min(MAX_MS, offset + steps * STEP_MS));
        try {
            track.put("offset", offset);
            if (api != null) api.later("PUT", "/api/subs/offset", new JSONObject().put("path", path).put("track", track.optString("id")).put("ms", offset).toString(), null);
        } catch (JSONException ignored) { }
        shown = null;
    }

    private long saidAt;

    /** Called often while playing. */
    void tick(long position) {
        String now = track == null ? "" : cues.at(position - offset);
        if (now.equals(shown) && SystemClock.elapsedRealtime() - saidAt < 1000) return;
        saidAt = SystemClock.elapsedRealtime();
        shown = now;
        Overlay.player(context, now, track == null ? "" : cues.next(position - offset), store.now);
        if (view != null) view.setCues(now.isEmpty() ? Collections.emptyList() : Collections.singletonList(new Cue.Builder().setText(now).build()));
    }
}
