package com.davidho.mediaexplorer;

import android.content.Context;
import org.json.JSONObject;

/** The player's Subtitles panel: which track, a translation, its timing and its look. */
final class SubsSheet {
    private static final String[] COLORS = {"#ffffff", "#ffe98a", "#9fe8ff", "#b8f5a0"};
    private static final int[] COLOR_NAMES = {R.string.white, R.string.yellow, R.string.blue, R.string.green};
    private static final int[] SHOW_NAMES = {R.string.original, R.string.translation, R.string.both};
    private static final String[] LANG_NAMES = {"繁體中文", "简体中文", "English"};

    private final Context ui;
    private final Subtitles subs;
    private final SoundStore store;
    private final Runnable floating;
    private final boolean picture, pictureOn;
    private final Chose chose;
    private final Sounds sounds;
    final Sheet view;

    /** A track, null for off, or the pictures inside the video. */
    interface Chose {
        void chose(JSONObject track, boolean pictures);
    }

    /** The video's sound tracks; a section is shown when there are two or more. */
    interface Sounds {
        String[] names();
        int playing();
        void pick(int index);
    }

    SubsSheet(Context ui, Subtitles subs, SoundStore store, boolean hasPictures, boolean pictureOn, Chose chose, Sounds sounds, Runnable floating, Runnable closed) {
        this.ui = ui;
        this.subs = subs;
        this.store = store;
        this.picture = hasPictures;
        this.pictureOn = pictureOn;
        this.chose = chose;
        this.sounds = sounds;
        this.floating = floating;
        view = new Sheet(ui, R.string.subtitles, closed);
        fill();
    }

    void fill() {
        view.clear();
        String[] tracks = sounds.names();
        if (tracks.length > 1) {
            view.chips(ui.getString(R.string.sound_track), tracks, sounds.playing(), i -> {
                sounds.pick(i);
                view.close();
            });
            view.note(ui.getString(R.string.subtitles));
        }
        int n = subs.tracks.length();
        if (n == 0 && !picture) view.note(ui.getString(R.string.no_subs));
        else {
            String[] names = new String[n + 1 + (picture ? 1 : 0)];
            int chosen = subs.track == null ? 0 : -1;
            names[0] = ui.getString(R.string.off);
            for (int i = 0; i < n; i++) {
                JSONObject t = subs.tracks.optJSONObject(i);
                names[i + 1] = t.optString("label");
                if (t == subs.track) chosen = i + 1;
            }
            if (picture) names[n + 1] = ui.getString(R.string.picture_subs);
            if (pictureOn) chosen = n + 1;
            view.chips(null, names, chosen, i -> {
                boolean pictures = picture && i == n + 1;
                chose.chose(i == 0 || pictures ? null : subs.tracks.optJSONObject(i - 1), pictures);
                view.close();
            });
        }
        if (subs.track != null) {
            if (subs.online()) translation();
            view.chips(ui.getString(R.string.timing, String.format(java.util.Locale.ROOT, "%+.1f", subs.offsetMs() / 1000.0)),
                new String[]{ui.getString(R.string.earlier), ui.getString(R.string.later), ui.getString(R.string.reset)}, -1, i -> {
                    subs.move(i == 0 ? -1 : i == 1 ? 1 : 0);
                    fill();
                });
        }
        look();
        view.toggle(ui.getString(R.string.float_lyrics), Overlay.wanted(ui), floating);

    }

    private void translation() {
        String[] shows = new String[SHOW_NAMES.length];
        for (int i = 0; i < shows.length; i++) shows[i] = ui.getString(SHOW_NAMES[i]);
        int show = java.util.Arrays.asList(Subtitles.SHOWS).indexOf(subs.show());
        view.chips(null, shows, show, i -> {
            subs.shows(Subtitles.SHOWS[i], subs.lang());
            fill();
        });
        if (show == 0) return;
        view.chips(null, LANG_NAMES, java.util.Arrays.asList(Subtitles.LANGS).indexOf(subs.lang()), i -> {
            subs.shows(subs.show(), Subtitles.LANGS[i]);
            fill();
        });
        String state = subs.translation == null ? "" : subs.translation.optString("state");
        if ("waiting".equals(state)) view.note(ui.getString(R.string.translating, subs.translation.optInt("done"), subs.translation.optInt("total")));
        else if ("failed".equals(state) || "none".equals(state)) {
            if ("failed".equals(state)) view.note(subs.translation.optString("problem"));
            view.chips(null, new String[]{ui.getString(R.string.translate)}, 0, i -> subs.translate());
        }
    }

    private void set(String key, Object value, boolean done) {
        if (done) store.set("subs", key, value);
        else store.preview("subs", key, value);
    }

    private void look() {
        SoundSettings s = store.now;
        view.slider(ui.getString(R.string.text_size), 60, 200, (int) Math.round(s.subSize * 100), v -> v + " %", (v, done) -> set("size", v / 100.0, done));
        String[] colors = new String[COLORS.length];
        for (int i = 0; i < colors.length; i++) colors[i] = ui.getString(COLOR_NAMES[i]);
        view.chips(ui.getString(R.string.color), colors, java.util.Arrays.asList(COLORS).indexOf(s.subColor), i -> {
            set("color", COLORS[i], true);
            fill();
        });
        view.slider(ui.getString(R.string.backdrop), 0, 100, (int) Math.round(s.subBack * 100), v -> v + " %", (v, done) -> set("back", v / 100.0, done));
        view.slider(ui.getString(R.string.height), 0, 88, (int) Math.round(s.subPos), v -> v + " %", (v, done) -> set("pos", v, done));
    }
}
