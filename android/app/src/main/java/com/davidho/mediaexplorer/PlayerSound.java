package com.davidho.mediaexplorer;

import android.content.Context;
import android.os.Looper;
import androidx.annotation.OptIn;
import androidx.media3.common.Player;
import androidx.media3.common.util.UnstableApi;
import androidx.media3.exoplayer.DefaultRenderersFactory;
import androidx.media3.exoplayer.ExoPlayer;
import androidx.media3.exoplayer.PlayerMessage;
import androidx.media3.exoplayer.SeekParameters;
import org.json.JSONException;
import org.json.JSONObject;

/**
 * What the sound settings do around one player: the filters, the volume cap, one loudness for every
 * work, the A-B loop of a file and the sleep timer. Used on the main thread.
 */
@OptIn(markerClass = UnstableApi.class)
final class PlayerSound {
    private static final long FADE_MS = 15_000; // as on the page

    final SoundStore store;
    private final SoundProcessor processor = new SoundProcessor();
    private final Api api;
    private final Context context;
    private ExoPlayer player;
    private String path = "";
    private Double lufs;
    private float fade = 1;
    private PlayerMessage loop;
    Double loopStart; // point A of a loop with no end yet; only of the file that plays
    private Runnable told; // the settings changed
    long sleepAt; // 0: no timer

    PlayerSound(Context c, Api api) {
        context = c.getApplicationContext();
        this.api = api;
        store = new SoundStore(context, api, this::apply);
    }

    DefaultRenderersFactory renderers() {
        processor.set(store.now, null);
        return processor.renderers(context);
    }

    void use(ExoPlayer p, Runnable whenChanged) {
        player = p;
        told = whenChanged;
        store.refresh();
        apply();
    }

    private void apply() {
        if (player == null) return;
        processor.set(store.now, lufs);
        player.setVolume((float) store.now.volumeCap * fade);
        loop();
        if (told != null) told.run();
    }

    /** Another file plays: its loudness and its loop. */
    void track(String next) {
        if (!next.equals(path)) loopStart = null;
        path = next;
        lufs = null;
        apply();
        if (api == null) return;
        api.later("GET", "/api/loudness?path=" + Api.query(next), null, text -> {
            if (text == null || !next.equals(path)) return;
            try {
                Object v = new JSONObject(text).opt("lufs");
                if (v instanceof Number) lufs = ((Number) v).doubleValue();
                apply();
            } catch (JSONException ignored) { }
        });
    }

    // ---- A-B ----

    /** {a, b, on} of the file that plays, or null. */
    JSONObject loopOf() {
        JSONObject loops = store.raw.optJSONObject("loops");
        return loops == null ? null : loops.optJSONObject(path);
    }

    /** null takes the loop away. */
    void setLoop(Double a, Double b, boolean on) {
        try {
            store.set("loops", path, a == null ? null : new JSONObject().put("a", (double) a).put("b", (double) b).put("on", on));
        } catch (JSONException ignored) { }
    }

    private void loop() {
        if (loop != null) loop.cancel();
        loop = null;
        JSONObject l = loopOf();
        if (l == null || !l.optBoolean("on", true)) return;
        long a = Math.round(l.optDouble("a", -1) * 1000), b = Math.round(l.optDouble("b", -1) * 1000);
        if (a < 0 || b <= a || player.getMediaItemCount() == 0) return;
        loop = player.createMessage((type, payload) -> {
            // The player's own seeking is rough on purpose; a loop has to come back to the spot.
            SeekParameters was = player.getSeekParameters();
            player.setSeekParameters(SeekParameters.EXACT);
            player.seekTo(a);
            player.setSeekParameters(was);
        }).setPosition(player.getCurrentMediaItemIndex(), b).setDeleteAfterDelivery(false).setLooper(Looper.getMainLooper()).send();
    }

    // ---- the sleep timer ----

    private final Runnable tick = new Runnable() {
        @Override public void run() {
            long left = sleepAt - System.currentTimeMillis();
            if (left <= 0) {
                sleepAt = 0;
                player.pause();
                fade = 1;
                apply();
                return;
            }
            float f = Math.min(1, left / (float) FADE_MS);
            if (f != fade) {
                fade = f;
                player.setVolume((float) store.now.volumeCap * fade);
            }
            Api.MAIN.postDelayed(this, left > FADE_MS ? left - FADE_MS : 200);
        }
    };

    void sleepIn(long ms) {
        Api.MAIN.removeCallbacks(tick);
        sleepAt = ms > 0 ? System.currentTimeMillis() + ms : 0;
        fade = 1;
        if (player != null) player.setVolume((float) store.now.volumeCap);
        if (ms > 0) Api.MAIN.post(tick);
    }

    /** For the buttons and the double tap. */
    long skipMs(boolean forward) {
        return (forward ? store.now.skipForward : store.now.skipBack) * 1000L;
    }

    /** The player as the buttons see it: they skip by the chosen lengths. */
    Player buttons(Player p) {
        return new androidx.media3.common.ForwardingPlayer(p) {
            @Override public long getSeekBackIncrement() { return skipMs(false); }
            @Override public long getSeekForwardIncrement() { return skipMs(true); }
            @Override public void seekBack() { p.seekTo(Math.max(0, p.getCurrentPosition() - skipMs(false))); }
            @Override public void seekForward() {
                long to = p.getCurrentPosition() + skipMs(true);
                p.seekTo(p.getDuration() > 0 ? Math.min(p.getDuration(), to) : to);
            }
        };
    }

    void stop() {
        Api.MAIN.removeCallbacks(tick);
        if (loop != null) loop.cancel();
        player = null;
    }
}
