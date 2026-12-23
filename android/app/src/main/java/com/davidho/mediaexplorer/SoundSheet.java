package com.davidho.mediaexplorer;

import android.content.Context;
import java.util.Arrays;
import java.util.List;
import java.util.Locale;
import org.json.JSONObject;

/** The player's Sound panel. The custom curve and the hearing test stay on the web page. */
final class SoundSheet {
    private static final int[] SKIPS = {5, 10, 15, 30, 60};
    private static final int[] PRESET_NAMES = {R.string.eq_flat, R.string.eq_voice, R.string.eq_whisper, R.string.eq_soft, R.string.eq_close,
        R.string.eq_bass, R.string.eq_treble, R.string.eq_music, R.string.eq_night, R.string.eq_custom};

    private final Context ui;
    private final PlayerSound sound;
    private final java.util.function.LongSupplier position;
    final Sheet view;

    SoundSheet(Context ui, PlayerSound sound, java.util.function.LongSupplier position, Runnable closed) {
        this.ui = ui;
        this.sound = sound;
        this.position = position;
        view = new Sheet(ui, R.string.sound, closed);
        fill();
    }

    private void save(String part, String key, Object value) {
        sound.store.set(part, key, value);
        fill();
    }

    void fill() {
        SoundStore store = sound.store;
        SoundSettings s = store.now;
        view.clear();
        view.slider(ui.getString(R.string.volume_limit), 10, 100, (int) Math.round(s.volumeCap * 100), v -> v + " %", (v, done) -> {
            if (done) store.set("volumeCap", null, v / 100.0);
            else store.preview("volumeCap", null, v / 100.0);
        });
        view.slider(ui.getString(R.string.balance), -12, 12, (int) Math.round(s.balanceDb), v -> v == 0 ? ui.getString(R.string.centre)
            : ui.getString(v > 0 ? R.string.right_louder : R.string.left_louder, Math.abs(v)), (v, done) -> {
            if (done) store.set("balanceDb", null, v);
            else store.preview("balanceDb", null, v);
        });

        List<String> keys = SoundSettings.PRESETS;
        String[] names = new String[keys.size()];
        for (int i = 0; i < names.length; i++) names[i] = ui.getString(PRESET_NAMES[i]);
        view.chips(ui.getString(R.string.equaliser), names, s.eqOn ? keys.indexOf(s.preset) : 0, i -> {
            store.set("eq", "on", true);
            save("eq", "preset", keys.get(i));
        });

        if (s.profile != null) view.toggle(ui.getString(R.string.hearing), s.hearingOn, () -> save("hearing", "on", !s.hearingOn));
        view.toggle(ui.getString(R.string.match), s.matchOn, () -> save("match", "on", !s.matchOn));

        JSONObject loop = sound.loopOf();
        Double a = sound.loopStart;
        boolean looping = loop != null && loop.optBoolean("on", true);
        String from = a != null ? Gestures.time((long) (a * 1000)) : loop != null ? Gestures.time((long) (loop.optDouble("a") * 1000)) : null;
        String to = a == null && loop != null ? Gestures.time((long) (loop.optDouble("b") * 1000)) : null;
        view.chips(ui.getString(R.string.loop) + (from == null ? "" : " · " + from + " – " + (to == null ? "…" : to)),
            new String[]{ui.getString(R.string.loop_a), ui.getString(R.string.loop_b), ui.getString(R.string.loop_clear)},
            looping ? 1 : a != null ? 0 : -1, this::loop);

        skip(R.string.skip_back, s.skipBack, "back");
        skip(R.string.skip_forward, s.skipForward, "forward");
        view.note(ui.getString(R.string.sound_web));
    }

    private void loop(int which) {
        double now = position.getAsLong() / 1000.0;
        Double a = sound.loopStart;
        if (which == 0) sound.loopStart = Math.round(now * 10) / 10.0;
        else if (which == 1) {
            JSONObject old = sound.loopOf();
            double from = a != null ? a : old != null ? old.optDouble("a") : 0;
            if (now > from + 0.5) {
                sound.loopStart = null;
                sound.setLoop(from, Math.round(now * 10) / 10.0, true);
            }
        } else {
            sound.loopStart = null;
            sound.setLoop(null, null, false);
        }
        fill();
    }

    private void skip(int name, int now, String key) {
        String[] names = new String[SKIPS.length];
        for (int i = 0; i < names.length; i++) names[i] = ui.getString(R.string.seconds, SKIPS[i]);
        view.chips(String.format(Locale.ROOT, "%s · %s", ui.getString(name), ui.getString(R.string.seconds, now)), names,
            Arrays.binarySearch(SKIPS, now), i -> save("skip", key, SKIPS[i]));
    }
}
