package com.davidho.mediaexplorer;

import android.content.Context;
import android.net.Uri;
import android.os.Looper;
import android.widget.Toast;
import androidx.annotation.OptIn;
import androidx.media3.common.AudioAttributes;
import androidx.media3.common.C;
import androidx.media3.common.MediaItem;
import androidx.media3.common.PlaybackException;
import androidx.media3.common.Player;
import androidx.media3.common.util.UnstableApi;
import androidx.media3.exoplayer.ExoPlayer;
import java.io.File;
import java.util.List;
import org.json.JSONObject;

/**
 * Plays audio kept on the phone, with no screen of its own: the notification and the lock screen
 * come from {@link PlaybackService}. Main thread only.
 */
@OptIn(markerClass = UnstableApi.class)
final class OfflineAudio {
    static OfflineAudio live;
    static Runnable changed; // the list's bar

    private final Context app;
    private final ExoPlayer player;
    private final PlayerSound sound;
    private final List<JSONObject> items; // {path, file, title, work}
    PlaybackService.Buttons pageButtons;
    private final Runnable save = new Runnable() {
        @Override public void run() {
            if (player.isPlaying()) keep(player.getCurrentMediaItemIndex(), player.getCurrentPosition(), false);
            Api.MAIN.postDelayed(this, 10_000);
        }
    };

    static void play(Context c, List<JSONObject> items, int index) {
        PlaybackService.Buttons page = live != null ? live.pageButtons : PlaybackService.buttons;
        if (live != null) live.release();
        live = new OfflineAudio(c.getApplicationContext(), items, index);
        live.pageButtons = page;
    }

    private OfflineAudio(Context c, List<JSONObject> items, int index) {
        app = c;
        this.items = items;
        sound = new PlayerSound(app, null);
        player = new ExoPlayer.Builder(app, sound.renderers()).setLooper(Looper.getMainLooper())
            .setAudioAttributes(new AudioAttributes.Builder().setUsage(C.USAGE_MEDIA).setContentType(C.AUDIO_CONTENT_TYPE_MUSIC).build(), true)
            .setHandleAudioBecomingNoisy(true)
            .setWakeMode(C.WAKE_MODE_LOCAL)
            .build();
        for (JSONObject o : items) player.addMediaItem(MediaItem.fromUri(Uri.fromFile(new File(o.optString("file")))));
        player.seekTo(index, Offline.place(app, items.get(index).optString("path")));
        player.addListener(listener);
        sound.use(player, null);
        sound.track(items.get(index).optString("path"));
        player.prepare();
        player.play();
        PlaybackService.buttons = (action, pos) -> Api.MAIN.post(() -> button(action, pos));
        Api.MAIN.postDelayed(save, 10_000);
    }

    private final Player.Listener listener = new Player.Listener() {
        @Override public void onPositionDiscontinuity(Player.PositionInfo from, Player.PositionInfo to, int reason) {
            if (from.mediaItemIndex == to.mediaItemIndex) return;
            keep(from.mediaItemIndex, from.positionMs, reason == Player.DISCONTINUITY_REASON_AUTO_TRANSITION);
            sound.track(items.get(to.mediaItemIndex).optString("path"));
        }

        @Override public void onPlaybackStateChanged(int state) {
            if (state == Player.STATE_ENDED) {
                keep(player.getCurrentMediaItemIndex(), player.getDuration(), true);
                stop();
            } else tell();
        }

        @Override public void onPlayerError(PlaybackException e) {
            Toast.makeText(app, Overlay.words(app).getString(R.string.cannot_play), Toast.LENGTH_LONG).show();
            Api.MAIN.post(OfflineAudio::stop);
        }

        @Override public void onIsPlayingChanged(boolean playing) {
            if (!playing) keep(player.getCurrentMediaItemIndex(), player.getCurrentPosition(), false);
            tell();
        }
    };

    private void keep(int index, long position, boolean finished) {
        JSONObject o = items.get(index);
        long duration = index == player.getCurrentMediaItemIndex() && player.getDuration() != C.TIME_UNSET ? player.getDuration() : o.optLong("durationMs");
        if (player.getPlaybackState() == Player.STATE_ENDED && !finished) return; // already noted
        Offline.keepPlace(app, o.optString("path"), position, duration, finished);
    }

    String title() {
        JSONObject o = items.get(player.getCurrentMediaItemIndex());
        return hidden(o) ? Overlay.words(app).getString(R.string.hidden_title) : o.optString("title");
    }

    private boolean hidden(JSONObject item) {
        return Offline.hidden(app, item.optString("kept"));
    }

    boolean playing() {
        return player.getPlayWhenReady();
    }

    void button(String action, long pos) {
        if (live != this) return;
        switch (action) {
            case "play": player.play(); break;
            case "pause": player.pause(); break;
            case "toggle": player.setPlayWhenReady(!player.getPlayWhenReady()); break;
            case "next": player.seekToNextMediaItem(); break;
            case "prev": player.seekToPrevious(); break;
            case "back": player.seekTo(Math.max(0, player.getCurrentPosition() - sound.skipMs(false))); break;
            case "forward": player.seekTo(player.getCurrentPosition() + sound.skipMs(true)); break;
            case "seek": player.seekTo(pos); break;
            case "stop": stop(); break;
            default:
        }
    }

    void tell() {
        if (live != this) return;
        PlaybackService.Now n = new PlaybackService.Now();
        n.title = title();
        JSONObject o = items.get(player.getCurrentMediaItemIndex());
        n.artist = hidden(o) ? "" : o.optString("work");
        n.playing = player.getPlayWhenReady() && player.getPlaybackState() != Player.STATE_ENDED;
        n.positionMs = player.getCurrentPosition();
        n.durationMs = player.getDuration() == C.TIME_UNSET ? 0 : player.getDuration();
        if (n.playing || PlaybackService.now != null) PlaybackService.update(app, n);
        if (changed != null) changed.run();
    }

    private void release() {
        Api.MAIN.removeCallbacks(save);
        keep(player.getCurrentMediaItemIndex(), player.getCurrentPosition(), false);
        player.removeListener(listener);
        sound.stop();
        player.release();
    }

    static void stop() {
        OfflineAudio a = live;
        if (a == null) return;
        a.release();
        live = null;
        PlaybackService.buttons = a.pageButtons;
        PlaybackService.update(a.app, null);
        if (changed != null) changed.run();
    }
}
