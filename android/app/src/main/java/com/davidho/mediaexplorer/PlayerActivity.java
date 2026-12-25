package com.davidho.mediaexplorer;

import android.app.Activity;
import android.app.ActivityOptions;
import android.app.AlertDialog;
import android.content.Context;
import android.content.Intent;
import android.content.pm.ActivityInfo;
import android.content.res.Configuration;
import android.graphics.Color;
import android.graphics.Rect;
import android.graphics.Typeface;
import android.media.AudioManager;
import android.media.audiofx.LoudnessEnhancer;
import android.net.Uri;
import android.os.Build;
import android.os.Bundle;
import android.os.Handler;
import android.os.Looper;
import android.os.SystemClock;
import android.provider.Settings;
import android.util.Log;
import android.util.TypedValue;
import android.view.ContextThemeWrapper;
import android.view.Gravity;
import android.view.View;
import android.view.ViewGroup;
import android.view.WindowInsets;
import android.view.WindowInsetsController;
import android.view.WindowManager;
import android.view.animation.DecelerateInterpolator;
import android.widget.FrameLayout;
import android.widget.HorizontalScrollView;
import android.widget.ImageView;
import android.widget.LinearLayout;
import android.widget.TextView;
import android.widget.Toast;
import androidx.annotation.OptIn;
import androidx.media3.common.AudioAttributes;
import androidx.media3.common.C;
import androidx.media3.common.Format;
import androidx.media3.common.MediaItem;
import androidx.media3.common.MediaMetadata;
import androidx.media3.common.MimeTypes;
import androidx.media3.common.PlaybackException;
import androidx.media3.common.PlaybackParameters;
import androidx.media3.common.Player;
import androidx.media3.common.TrackSelectionOverride;
import androidx.media3.common.TrackSelectionParameters;
import androidx.media3.common.Tracks;
import androidx.media3.common.util.UnstableApi;
import androidx.media3.common.util.Util;
import androidx.media3.database.StandaloneDatabaseProvider;
import androidx.media3.datasource.DefaultDataSource;
import androidx.media3.datasource.DefaultHttpDataSource;
import androidx.media3.datasource.cache.CacheDataSource;
import androidx.media3.datasource.cache.LeastRecentlyUsedCacheEvictor;
import androidx.media3.datasource.cache.SimpleCache;
import androidx.media3.exoplayer.DefaultLoadControl;
import androidx.media3.exoplayer.ExoPlaybackException;
import androidx.media3.exoplayer.ExoPlayer;
import androidx.media3.exoplayer.SeekParameters;
import androidx.media3.exoplayer.source.DefaultMediaSourceFactory;
import androidx.media3.ui.AspectRatioFrameLayout;
import androidx.media3.ui.DefaultTimeBar;
import androidx.media3.ui.PlayerView;
import androidx.media3.ui.SubtitleView;
import java.io.File;
import java.util.ArrayList;
import java.util.Collections;
import java.util.List;
import java.util.Locale;
import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

/**
 * Plays videos straight from their original file with the phone's own decoder, so a jump reads the
 * file at the new place instead of starting a new conversion on the server. The page opens it with a
 * queue and hears through {@link Events} where playing stopped.
 */
@OptIn(markerClass = UnstableApi.class)
public class PlayerActivity extends Activity implements Gestures.Host {
    /** What the page asked for. Not in the intent, which can't carry a long queue. */
    static JSONObject request;
    static String server, cookie;
    static PlayerActivity live; // main thread only

    private static final Typeface MEDIUM = Typeface.create("sans-serif-medium", Typeface.NORMAL);
    private static final long SAVE_MS = 10_000, CACHE_BYTES = 1L << 30, NEAR_US = 1_000_000;
    private JSONObject req;
    private static SimpleCache cache; // one per process: a second one on the same folder fails

    private final Handler handler = new Handler(Looper.getMainLooper());
    private final List<JSONObject> items = new ArrayList<>();
    private ExoPlayer player;
    private PlayerView view;
    private SubtitleView subsView; // the server's tracks, drawn by the app
    private Context ui; // this screen with its words in the chosen language, whatever the phone's is
    private Gestures gestures;
    private LinearLayout top, head, pills; // head: back and the title
    private TextView title, hud, unlock;
    private AudioManager audio;
    private LoudnessEnhancer louder;
    private PlayerSound sound;
    private Sheet sheet; // the panel that is open, or null
    private String skips = ""; // the lengths the buttons show
    private Subtitles subs;
    private Runnable subsChanged; // draws the open Subtitles panel again
    private boolean pictureSubs; // the player's own drawing of subtitles that are pictures
    private String subPref = "";
    private Api api; // null for files kept on the phone
    private Bookmarks marks; // null for files kept on the phone
    private Sheet marksSheet; // the Bookmarks panel, while it is open
    private TextView saved; // "Bookmark saved", pressed to undo
    private final Runnable hideSaved = () -> fade(saved, false);
    private int audioPick = -1; // the sound track picked for this file, -1: none; the page is told
    private final Runnable subsTick = new Runnable() {
        @Override public void run() {
            if (closed) return;
            subs.tick(player.getCurrentPosition());
            handler.postDelayed(this, 100);
        }
    };
    PlaybackService.Buttons pageButtons; // who gets the notification's buttons afterwards
    private boolean offline; // files kept on the phone: no server is needed
    private boolean background, quiet, closed, locked, vertical, chinese, scrubbing, resumeAfterScrub;
    private float brightness = -1, rate = 1;
    private int boost = 100, fit;
    private long jumpedAt, startAt; // startAt: where a file just come to is about to go on
    private final Runnable hideHud = () -> fade(hud, false);
    private final Runnable hideUnlock = () -> fade(unlock, false);
    private final Runnable save = new Runnable() {
        @Override public void run() {
            if (player.isPlaying()) report(player.getCurrentMediaItemIndex(), player.getCurrentPosition(), false, false, "");
            handler.postDelayed(this, SAVE_MS);
        }
    };

    static void open(Activity from, JSONObject r, String server, String cookie) {
        OfflineAudio.stop();
        request = r;
        PlayerActivity.server = server;
        PlayerActivity.cookie = cookie;
        from.startActivity(new Intent(from, PlayerActivity.class),
            ActivityOptions.makeCustomAnimation(from, android.R.anim.fade_in, android.R.anim.fade_out).toBundle());
    }

    @Override protected void onCreate(Bundle saved) {
        super.onCreate(saved);
        JSONObject r = req = request;
        request = null; // a screen made anew must not start the old queue again
        JSONArray list = r == null ? null : r.optJSONArray("items");
        if (list == null || list.length() == 0) { // the app was ended meanwhile; the last place is saved
            closed = true;
            finish();
            return;
        }
        live = this;
        audio = getSystemService(AudioManager.class);
        background = r.optBoolean("background");
        quiet = r.optBoolean("privacy");
        rate = (float) r.optDouble("rate", 1);
        chinese = "zh".equals(r.optString("lang"));
        offline = r.optBoolean("offline");
        build();
        start(r, list);
        pageButtons = PlaybackService.buttons;
        PlaybackService.buttons = (action, pos) -> runOnUiThread(() -> button(action, pos));
        handler.postDelayed(save, SAVE_MS);
    }

    // ---- playing ----

    private static synchronized SimpleCache cache(Context c) {
        if (cache == null) {
            Context app = c.getApplicationContext();
            cache = new SimpleCache(new File(app.getCacheDir(), "video"), new LeastRecentlyUsedCacheEvictor(CACHE_BYTES),
                new StandaloneDatabaseProvider(app));
        }
        return cache;
    }

    private void start(JSONObject r, JSONArray list) {
        DefaultHttpDataSource.Factory http = new DefaultHttpDataSource.Factory().setConnectTimeoutMs(15_000)
            .setReadTimeoutMs(30_000); // a sleeping drive takes a while
        if (cookie != null) http.setDefaultRequestProperties(Collections.singletonMap("Cookie", cookie));
        // What was read stays on the phone for a while, so going back costs nothing.
        CacheDataSource.Factory data = new CacheDataSource.Factory().setCache(cache(this)).setUpstreamDataSourceFactory(http)
            .setFlags(CacheDataSource.FLAG_IGNORE_CACHE_ON_ERROR);
        api = offline ? null : new Api(server, cookie);
        sound = new PlayerSound(this, api);
        player = new ExoPlayer.Builder(this, sound.renderers())
            .setMediaSourceFactory(new DefaultMediaSourceFactory(new DefaultDataSource.Factory(this, data))) // files on the phone, not cached
            .setLoadControl(new DefaultLoadControl.Builder().setBufferDurationsMs(50_000, 120_000, 500, 1_500).build())
            .setAudioAttributes(new AudioAttributes.Builder().setUsage(C.USAGE_MEDIA).setContentType(C.AUDIO_CONTENT_TYPE_MOVIE).build(), true)
            .setHandleAudioBecomingNoisy(true)
            .setWakeMode(C.WAKE_MODE_NETWORK)
            .build();
        // A keyframe this close is as good as the exact spot, and much quicker to show.
        player.setSeekParameters(new SeekParameters(NEAR_US, NEAR_US));
        player.setPreloadConfiguration(new ExoPlayer.PreloadConfiguration(10_000_000L));
        player.setPlaybackParameters(new PlaybackParameters(rate));
        if ("one".equals(r.optString("repeat"))) player.setRepeatMode(Player.REPEAT_MODE_ONE);
        else if ("all".equals(r.optString("repeat"))) player.setRepeatMode(Player.REPEAT_MODE_ALL);
        String lang = r.optString("subLang");
        // The sound track's language chosen last, here or on the site.
        String sounds = r.optString("audioLang");
        if (sounds.isEmpty()) sounds = getSharedPreferences("app", MODE_PRIVATE).getString("audioLang", "");
        else getSharedPreferences("app", MODE_PRIVATE).edit().putString("audioLang", sounds).apply(); // for kept files
        player.setTrackSelectionParameters(player.getTrackSelectionParameters().buildUpon()
            .setPreferredAudioLanguage(sounds.isEmpty() ? null : sounds)
            .setTrackTypeDisabled(C.TRACK_TYPE_TEXT, "off".equals(lang))
            .setPreferredTextLanguage(lang.isEmpty() || "off".equals(lang) ? null : lang).build());
        List<MediaItem> queue = new ArrayList<>();
        for (int i = 0; i < list.length(); i++) {
            JSONObject o = list.optJSONObject(i);
            if (o == null || !o.optString("url").startsWith(offline ? "file:" : "/")) continue;
            items.add(o);
            queue.add(item(o));
        }
        if (queue.isEmpty()) {
            close(false);
            return;
        }
        int index = Math.max(0, Math.min(queue.size() - 1, r.optInt("index")));
        player.addListener(listener);
        player.setMediaItems(queue, index, Math.max(0, r.optLong("positionMs")));
        view.setPlayer(sound.buttons(player));
        sound.use(player, this::soundChanged);
        sound.track(items.get(index).optString("path"));
        subPref = lang;
        subs = new Subtitles(this, api, sound.store, this::subsListed);
        subs.draw(subsView);
        subs.file(items.get(index), lang);
        if (api != null) {
            marks = new Bookmarks(api, this::marksChanged);
            marks.file(items.get(index).optString("path"));
        }
        handler.post(subsTick);
        boost(r.optInt("boost", 100));
        long left = r.optLong("sleepMs");
        if (left > 0) sleepIn(left);
        player.setPauseAtEndOfMediaItems(r.optBoolean("sleepTrack"));
        named();
        player.prepare();
        player.play();
    }

    void addSubs(String path, String json) {
        for (int i = 0; i < items.size(); i++) {
            if (!items.get(i).optString("path").equals(path) || i == player.getCurrentMediaItemIndex()) continue;
            try {
                items.get(i).put("subs", new JSONArray(json));
            } catch (JSONException e) {
                return;
            }
            // replaceMediaItem would keep the old source, without the subtitles.
            player.addMediaItem(i + 1, item(items.get(i)));
            player.removeMediaItem(i);
        }
    }

    /** Subtitles that came before the screen was there. */
    static void addSubsToRequest(String path, String json) {
        JSONArray list = request == null ? null : request.optJSONArray("items");
        for (int i = 0; list != null && i < list.length(); i++) {
            JSONObject o = list.optJSONObject(i);
            if (o == null || !o.optString("path").equals(path)) continue;
            try {
                o.put("subs", new JSONArray(json));
            } catch (JSONException ignored) { }
        }
    }

    private MediaItem item(JSONObject o) {
        List<MediaItem.SubtitleConfiguration> subs = new ArrayList<>();
        JSONArray list = o.optJSONArray("subs");
        for (int i = 0; list != null && i < list.length(); i++) {
            JSONObject s = list.optJSONObject(i);
            if (s == null || !s.optString("url").startsWith("/")) continue;
            // The added part keeps an edited subtitle file from coming out of the cache.
            MediaItem.SubtitleConfiguration.Builder b = new MediaItem.SubtitleConfiguration.Builder(
                Uri.parse(server + s.optString("url") + "?n=" + System.currentTimeMillis()))
                .setMimeType(MimeTypes.TEXT_VTT).setLabel(s.optString("name"));
            if (!s.optString("lang").isEmpty()) b.setLanguage(s.optString("lang"));
            if (s.optBoolean("on")) b.setSelectionFlags(C.SELECTION_FLAG_DEFAULT);
            subs.add(b.build());
        }
        return new MediaItem.Builder().setUri(offline ? o.optString("url") : server + o.optString("url")).setCustomCacheKey(o.optString("key"))
            .setMediaMetadata(new MediaMetadata.Builder().setTitle(o.optString("title")).build())
            .setSubtitleConfigurations(subs).build();
    }

    private final Player.Listener listener = new Player.Listener() {
        @Override public void onPositionDiscontinuity(Player.PositionInfo from, Player.PositionInfo to, int reason) {
            if (reason == Player.DISCONTINUITY_REASON_SEEK) jumpedAt = SystemClock.elapsedRealtime();
            if (from.mediaItemIndex == to.mediaItemIndex) return;
            boolean ended = reason == Player.DISCONTINUITY_REASON_AUTO_TRANSITION;
            report(from.mediaItemIndex, from.positionMs, ended, false, "");
            audioPick = -1;
            player.setTrackSelectionParameters(player.getTrackSelectionParameters().buildUpon().clearOverridesOfType(C.TRACK_TYPE_AUDIO).build());
            gestures.resetZoom();
            named();
            sound.track(items.get(to.mediaItemIndex).optString("path"));
            if (soundPanel != null) soundPanel.fill(); // point A was of the file before
            pictureSubs = false;
            nativeSubs(true); // until the server's list is there
            subs.file(items.get(to.mediaItemIndex), subPref);
            if (marks != null) marks.file(items.get(to.mediaItemIndex).optString("path"));
            // The next one goes on where it was left, like in the page.
            long at = ended ? items.get(to.mediaItemIndex).optLong("positionMs") : 0;
            startAt = at;
            if (at > 0) handler.post(() -> {
                if (closed) return; // given to the page meanwhile, with startAt
                startAt = 0;
                if (player.getCurrentMediaItemIndex() == to.mediaItemIndex) player.seekTo(at);
            });
        }

        @Override public void onPlaybackStateChanged(int state) {
            if (state == Player.STATE_READY && player.getDuration() != C.TIME_UNSET) {
                try {
                    items.get(player.getCurrentMediaItemIndex()).put("durationMs", player.getDuration());
                } catch (JSONException ignored) { }
            }
            if (state == Player.STATE_ENDED) close(true);
            else if (state == Player.STATE_READY && !player.isCurrentMediaItemSeekable() && player.getDuration() != C.TIME_UNSET) fallBack();
            tell();
        }

        @Override public void onTracksChanged(Tracks t) {
            if (t.isEmpty()) return;
            if (sheet != null && subsChanged != null) subsChanged.run(); // marks the track that plays now
            // Strictly: what only exceeds the decoder, like 10-bit video, plays with sound and a black
            // or wrong picture, and no error. A format the file reader skips leaves no video track at all.
            if (!t.isTypeSupported(C.TRACK_TYPE_VIDEO, false)) end(false, "video");
            else if (t.containsType(C.TRACK_TYPE_AUDIO) && !t.isTypeSupported(C.TRACK_TYPE_AUDIO, true)) fallBack(); // e.g. DTS sound
            else wishedSound();
        }

        @Override public void onRenderedFirstFrame() {
            // How long a jump takes is what this player is for: adb logcat -s MediaExplorer
            if (jumpedAt > 0) Log.i("MediaExplorer", "jump to " + Gestures.time(player.getCurrentPosition()) + " took " + (SystemClock.elapsedRealtime() - jumpedAt) + " ms");
            jumpedAt = 0;
        }

        @Override public void onPlayWhenReadyChanged(boolean play, int reason) {
            // "After this file" counts once.
            if (reason == Player.PLAY_WHEN_READY_CHANGE_REASON_END_OF_MEDIA_ITEM) player.setPauseAtEndOfMediaItems(false);
        }

        @Override public void onIsPlayingChanged(boolean playing) {
            if (playing) getWindow().addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON);
            else {
                getWindow().clearFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON);
                if (player.getPlaybackState() == Player.STATE_READY && !scrubbing)
                    report(player.getCurrentMediaItemIndex(), player.getCurrentPosition(), false, false, "");
            }
            tell();
        }

        @Override public void onAudioSessionIdChanged(int id) {
            boost(boost);
        }

        @Override public void onPlayerError(PlaybackException e) {
            boolean reading = e.errorCode >= 2000 && e.errorCode < 3000;
            if (!reading) {
                boolean video = e instanceof ExoPlaybackException && ((ExoPlaybackException) e).rendererFormat != null
                    && MimeTypes.isVideo(((ExoPlaybackException) e).rendererFormat.sampleMimeType);
                end(false, video ? "video" : "page");
                return;
            }
            if (isFinishing() || isDestroyed()) return;
            new AlertDialog.Builder(ui).setMessage(R.string.read_failed).setCancelable(false)
                .setPositiveButton(R.string.retry, (d, w) -> {
                    player.prepare();
                    player.play();
                })
                .setNegativeButton(R.string.close, (d, w) -> close(false)).show();
        }
    };

    /** Tells the page where a file stands. */
    private void report(int index, long pos, boolean finished, boolean last, String then) {
        if (index < 0 || index >= items.size()) return;
        JSONObject o = items.get(index);
        long dur = index == player.getCurrentMediaItemIndex() && player.getDuration() != C.TIME_UNSET ? player.getDuration() : o.optLong("durationMs");
        try {
            // Coming back to it later in the queue goes on from here.
            o.put("positionMs", finished || pos < 10_000 || (dur > 0 && pos > dur * 0.95) ? 0 : pos);
            if (offline) { // kept on the phone until the server has heard it, with the time it happened
                Offline.keepPlace(this, o.optString("path"), pos, dur, finished);
                return;
            }
            JSONObject told = new JSONObject();
            if (audioPick >= 0 && index == player.getCurrentMediaItemIndex()) told.put("audioTrack", audioPick);
            Events.post(this, told.put("type", "video").put("path", o.optString("path")).put("positionMs", Math.max(0, pos))
                .put("durationMs", dur).put("finished", finished).put("closed", last)
                .put("fallback", "page".equals(then) || "video".equals(then)).put("noPicture", "video".equals(then)).put("vertical", vertical).put("lang", chinese ? "zh" : "en").put("mx", "mx".equals(then))
                .put("sleepMs", sound.sleepAt > 0 ? Math.max(1, sound.sleepAt - System.currentTimeMillis()) : 0)
                .put("sleepTrack", player.getPauseAtEndOfMediaItems()));
        } catch (JSONException ignored) { }
    }

    /** @param then who goes on with the file: "page", "video" (the page, with the picture converted), "mx" or nobody ("") */
    private void end(boolean finished, String then) {
        if (closed) return;
        closed = true;
        // There is nobody to hand a kept file to.
        if (offline && !"".equals(then)) Toast.makeText(this, ui.getString(R.string.cannot_play), Toast.LENGTH_LONG).show();
        report(player.getCurrentMediaItemIndex(), startAt > 0 ? startAt : player.getCurrentPosition(), finished, true, then);
        PlaybackService.buttons = pageButtons;
        if (live == this) live = null;
        PlaybackService.update(this, null);
        player.stop();
        Overlay.hide();
        finish();
        fadeAway();
    }

    @SuppressWarnings("deprecation")
    private void fadeAway() {
        overridePendingTransition(android.R.anim.fade_in, android.R.anim.fade_out);
    }

    private void close(boolean finished) {
        end(finished, "");
    }

    /** The page plays this file instead, converted by the server. */
    private void fallBack() {
        end(false, "page");
    }

    private void button(String action, long pos) {
        if (closed) return;
        switch (action) {
            case "play": player.play(); break;
            case "pause": player.pause(); break;
            case "next": player.seekToNextMediaItem(); break;
            case "prev": player.seekToPrevious(); break;
            case "seek": player.seekTo(pos); break;
            case "stop": close(false); break;
            default:
        }
    }

    /** The notification and lock screen. */
    private void tell() {
        if (closed || items.isEmpty()) return;
        PlaybackService.Now n = new PlaybackService.Now();
        n.title = quiet ? getString(R.string.app_name) : items.get(player.getCurrentMediaItemIndex()).optString("title");
        n.artist = quiet ? "" : req.optString("from");
        n.playing = player.getPlayWhenReady() && player.getPlaybackState() != Player.STATE_ENDED;
        n.positionMs = player.getCurrentPosition();
        n.durationMs = player.getDuration() == C.TIME_UNSET ? 0 : player.getDuration();
        n.rate = player.getPlaybackParameters().speed;
        n.art = quiet ? null : PlaybackService.art;
        if (n.playing || PlaybackService.now != null) PlaybackService.update(this, n);
    }

    // ---- the screen ----

    private int dp(float v) {
        return Math.round(TypedValue.applyDimension(TypedValue.COMPLEX_UNIT_DIP, v, getResources().getDisplayMetrics()));
    }

    private TextView label(String text, int size) {
        TextView t = new TextView(ui);
        t.setText(text);
        t.setTextColor(Color.WHITE);
        t.setTextSize(size);
        t.setGravity(Gravity.CENTER);
        return t;
    }

    /** A pill in the top bar; what surrounds it is touched as well. */
    private void addPill(TextView t) {
        LinearLayout.LayoutParams p = new LinearLayout.LayoutParams(ViewGroup.LayoutParams.WRAP_CONTENT, dp(36));
        p.setMargins(dp(4), dp(6), dp(4), dp(6));
        pills.addView(t, p);
    }

    private TextView button(int text, Runnable does) {
        TextView t = label(ui.getString(text), 13);
        t.setTypeface(MEDIUM);
        t.setBackgroundResource(R.drawable.pill);
        t.setMinWidth(dp(48));
        t.setPadding(dp(14), 0, dp(14), 0);
        t.setOnClickListener(v -> does.run());
        return t;
    }

    @SuppressWarnings("ClickableViewAccessibility")
    private void build() {
        Configuration c = new Configuration();
        c.setLocale(chinese ? Locale.TRADITIONAL_CHINESE : Locale.ENGLISH);
        ContextThemeWrapper words = new ContextThemeWrapper(this, R.style.AppTheme);
        words.applyOverrideConfiguration(c);
        ui = words;
        FrameLayout root = new FrameLayout(this);
        root.setBackgroundColor(Color.BLACK);
        getWindow().setNavigationBarColor(0x80000000); // the picture stays behind the phone's buttons
        setContentView(root);
        view = new PlayerView(ui);
        view.setControllerShowTimeoutMs(3000); // stays while paused
        view.setControllerAutoShow(true);
        view.setShowBuffering(PlayerView.SHOW_BUFFERING_WHEN_PLAYING);
        view.setShowSubtitleButton(subs == null || !subs.listed());
        view.setTimeBarScrubbingEnabled(true);
        view.setKeepContentOnPlayerReset(true);
        root.addView(view, full());
        subsView = new SubtitleView(ui);
        root.addView(subsView, full());
        Subtitles.style(view.getSubtitleView(), sound == null ? new SoundSettings() : sound.store.now);
        DefaultTimeBar line = view.findViewById(androidx.media3.ui.R.id.exo_progress);
        if (line != null) {
            line.setPlayedColor(getColor(R.color.accent));
            line.setScrubberColor(getColor(R.color.text));
            line.setBufferedColor(0x66FFFFFF);
            line.setUnplayedColor(0x33FFFFFF);
        }

        gestures = new Gestures(this, getResources().getDisplayMetrics().density);
        // Reached only by touches no button or the seek bar took.
        view.setOnTouchListener((v, e) -> gestures.touch(e, v.getWidth(), v.getHeight()));

        top = new LinearLayout(ui);
        top.setPadding(dp(8), dp(4), dp(8), dp(20));
        top.setBackgroundResource(R.drawable.top_fade);
        ImageView back = new ImageView(ui);
        back.setImageResource(R.drawable.ic_back);
        back.setScaleType(ImageView.ScaleType.CENTER);
        back.setOnClickListener(v -> close(false));
        back.setContentDescription(ui.getString(R.string.close));
        head = new LinearLayout(ui);
        head.setGravity(Gravity.CENTER_VERTICAL);
        pills = new LinearLayout(ui);
        head.addView(back, new LinearLayout.LayoutParams(dp(48), dp(48)));
        title = label("", 16);
        title.setTypeface(MEDIUM);
        title.setPadding(dp(4), 0, dp(12), 0);
        title.setGravity(Gravity.START | Gravity.CENTER_VERTICAL);
        title.setMinHeight(dp(48)); // as many lines as it takes: all of it shows
        head.addView(title, new LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1));
        HorizontalScrollView scroll = new HorizontalScrollView(ui); // held upright they don't all fit
        scroll.setHorizontalScrollBarEnabled(false);
        scroll.addView(pills);
        addPill(button(R.string.sound, this::soundSheet));
        addPill(button(R.string.subtitles, this::subsSheet));
        if (!offline) addPill(button(R.string.bookmark, this::bookmark));
        addPill(button(R.string.fit, this::nextFit));
        addPill(button(R.string.rotate, () -> turn(!vertical)));
        addPill(button(R.string.lock, () -> lock(true)));
        TextView other = button(R.string.other_language, this::switchLanguage);
        other.setContentDescription(ui.getString(R.string.other_language_help));
        addPill(other);
        addPill(button(R.string.more, this::menu));
        top.addView(head);
        top.addView(scroll);
        arrange(getResources().getConfiguration());
        root.addView(top, new FrameLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT, Gravity.TOP));
        view.setControllerVisibilityListener((PlayerView.ControllerVisibilityListener) v -> showTop(!locked && v == View.VISIBLE));

        hud = label("", 20);
        hud.setTypeface(MEDIUM);
        hud.setBackgroundResource(R.drawable.hud);
        hud.setPadding(dp(20), dp(12), dp(20), dp(12));
        hud.setVisibility(View.GONE);
        root.addView(hud, new FrameLayout.LayoutParams(ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT, Gravity.CENTER));
        saved = label("", 14);
        saved.setBackgroundResource(R.drawable.hud);
        saved.setMinHeight(dp(48));
        saved.setPadding(dp(20), 0, dp(20), 0);
        saved.setVisibility(View.GONE);
        FrameLayout.LayoutParams low = new FrameLayout.LayoutParams(ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT, Gravity.BOTTOM | Gravity.CENTER_HORIZONTAL);
        low.bottomMargin = dp(104); // above the seek bar
        root.addView(saved, low);
        if (line != null) {
            line.setAdMarkerColor(Color.WHITE);
            line.setPlayedAdMarkerColor(Color.WHITE);
        }
        marksChanged();
        unlock = button(R.string.unlock, () -> lock(false));
        unlock.setBackgroundResource(R.drawable.hud);
        unlock.setMinHeight(dp(48));
        unlock.setVisibility(View.GONE);
        root.addView(unlock, new FrameLayout.LayoutParams(ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT, Gravity.START | Gravity.CENTER_VERTICAL));

        if (Build.VERSION.SDK_INT >= 28) {
            WindowManager.LayoutParams p = getWindow().getAttributes();
            p.layoutInDisplayCutoutMode = WindowManager.LayoutParams.LAYOUT_IN_DISPLAY_CUTOUT_MODE_SHORT_EDGES;
            getWindow().setAttributes(p);
        }
        root.setOnApplyWindowInsetsListener((v, in) -> {
            Rect b = phoneButtons(in);
            int left = b.left, up = 0, right = b.right;
            if (Build.VERSION.SDK_INT >= 28 && in.getDisplayCutout() != null) {
                left = Math.max(left, in.getDisplayCutout().getSafeInsetLeft());
                up = in.getDisplayCutout().getSafeInsetTop();
                right = Math.max(right, in.getDisplayCutout().getSafeInsetRight());
            }
            top.setPadding(dp(8) + left, dp(4) + up, dp(8) + right, dp(20));
            // The same room whether the phone's buttons show or not, so nothing jumps.
            View controls = view.findViewById(androidx.media3.ui.R.id.exo_controller);
            if (controls != null) controls.setPadding(b.left, 0, b.right, b.bottom);
            return in;
        });
        sheet = null;
        getSharedPreferences("app", MODE_PRIVATE).edit().putString("lang", chinese ? "zh" : "en").apply(); // one choice for the whole app
        hideBars();
    }

    private void open(Sheet s) {
        if (sheet != null) sheet.close();
        sheet = s;
        view.hideController();
        ((ViewGroup) view.getParent()).addView(s, full());
    }

    private SoundSheet soundPanel; // while it is open

    private void soundSheet() {
        SoundSheet s = new SoundSheet(ui, sound, player::getCurrentPosition, () -> {
            soundPanel = null;
            sheet = null;
            barsAsControls();
        });
        open(s.view);
        soundPanel = s;
    }

    private static final DecelerateInterpolator SOFT = new DecelerateInterpolator(2);

    /** Android's own setting for fewer animations is followed by itself. */
    private static void fade(View v, boolean in) {
        // Under a moving finger this comes many times a second: starting anew each time would never get anywhere.
        if (in && v.getVisibility() == View.VISIBLE && v.getTag() == null) return;
        v.setTag(in ? null : "leaving");
        if (in && v.getVisibility() != View.VISIBLE) {
            v.setAlpha(0);
            v.setVisibility(View.VISIBLE);
        }
        v.animate().alpha(in ? 1 : 0).setDuration(in ? 180 : 140).setInterpolator(SOFT)
            .withEndAction(in ? null : () -> v.setVisibility(View.GONE));
    }

    /** The upper bar slides in from the edge, together with the controls below. */
    private void showTop(boolean in) {
        bars(in);
        if (in && top.getVisibility() != View.VISIBLE) top.setTranslationY(-dp(16));
        fade(top, in);
        top.animate().translationY(in ? 0 : -dp(16));
    }

    /** Where the title takes more than two lines beside the buttons, always when held upright, they go under it. */
    private void arrange(Configuration c) {
        pills.measure(View.MeasureSpec.UNSPECIFIED, View.MeasureSpec.UNSPECIFIED);
        int beside = dp(c.screenWidthDp - 100) - pills.getMeasuredWidth(); // back, the edges and a hair
        boolean upright = c.orientation == Configuration.ORIENTATION_PORTRAIT
            || title.getPaint().measureText(title.getText().toString()) > 1.8f * beside;
        top.setOrientation(upright ? LinearLayout.VERTICAL : LinearLayout.HORIZONTAL);
        head.setLayoutParams(new LinearLayout.LayoutParams(upright ? ViewGroup.LayoutParams.MATCH_PARENT : 0, ViewGroup.LayoutParams.WRAP_CONTENT, upright ? 0 : 1));
    }

    @Override public void onConfigurationChanged(Configuration c) {
        super.onConfigurationChanged(c);
        if (top != null) arrange(c);
    }

    private static ViewGroup.LayoutParams full() {
        return new FrameLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.MATCH_PARENT);
    }

    /** The room the phone's own buttons (Back, Home) take, also while they are hidden. */
    @SuppressWarnings("deprecation")
    static Rect phoneButtons(WindowInsets in) {
        if (Build.VERSION.SDK_INT >= 30) {
            android.graphics.Insets i = in.getInsetsIgnoringVisibility(WindowInsets.Type.navigationBars());
            return new Rect(i.left, i.top, i.right, i.bottom);
        }
        return new Rect(in.getStableInsetLeft(), 0, in.getStableInsetRight(), in.getStableInsetBottom());
    }

    /** The phone's own buttons come and go with the controls. */
    @SuppressWarnings("deprecation")
    private void bars(boolean show) {
        if (!show) {
            hideBars();
            return;
        }
        if (Build.VERSION.SDK_INT >= 30) {
            WindowInsetsController c = getWindow().getInsetsController();
            if (c != null) c.show(WindowInsets.Type.navigationBars());
        } else {
            getWindow().getDecorView().setSystemUiVisibility(View.SYSTEM_UI_FLAG_FULLSCREEN | View.SYSTEM_UI_FLAG_LAYOUT_STABLE
                | View.SYSTEM_UI_FLAG_LAYOUT_FULLSCREEN | View.SYSTEM_UI_FLAG_LAYOUT_HIDE_NAVIGATION);
        }
    }

    @SuppressWarnings("deprecation")
    private void hideBars() {
        if (Build.VERSION.SDK_INT >= 30) {
            getWindow().setDecorFitsSystemWindows(false);
            WindowInsetsController c = getWindow().getInsetsController();
            if (c == null) return;
            c.setSystemBarsBehavior(WindowInsetsController.BEHAVIOR_SHOW_TRANSIENT_BARS_BY_SWIPE);
            c.hide(WindowInsets.Type.systemBars());
        } else {
            getWindow().getDecorView().setSystemUiVisibility(View.SYSTEM_UI_FLAG_IMMERSIVE_STICKY | View.SYSTEM_UI_FLAG_FULLSCREEN
                | View.SYSTEM_UI_FLAG_HIDE_NAVIGATION | View.SYSTEM_UI_FLAG_LAYOUT_STABLE | View.SYSTEM_UI_FLAG_LAYOUT_FULLSCREEN
                | View.SYSTEM_UI_FLAG_LAYOUT_HIDE_NAVIGATION);
        }
    }

    @Override public void onWindowFocusChanged(boolean on) {
        super.onWindowFocusChanged(on);
        if (on && view != null) barsAsControls();
    }

    private void barsAsControls() {
        bars(!locked && view.isControllerFullyVisible());
    }

    private void named() {
        title.setText(items.get(player.getCurrentMediaItemIndex()).optString("title"));
        arrange(getResources().getConfiguration());
    }

    private static final int[] FITS = {AspectRatioFrameLayout.RESIZE_MODE_FIT, AspectRatioFrameLayout.RESIZE_MODE_ZOOM, AspectRatioFrameLayout.RESIZE_MODE_FILL};

    /** The controls read their words only once, so the screen is built again around the same player. */
    private void switchLanguage() {
        chinese = !chinese;
        handler.removeCallbacks(hideHud);
        gestures.destroy();
        view.setPlayer(null);
        build();
        subs.draw(subsView);
        if (subs.listed() && !pictureSubs) nativeSubs(false);
        view.setResizeMode(FITS[fit]);
        view.setPlayer(sound.buttons(player));
        named();
        view.showController();
        report(player.getCurrentMediaItemIndex(), player.getCurrentPosition(), false, false, ""); // the page remembers it
    }

    private void nextFit() {
        int[] names = {R.string.fit_whole, R.string.fit_crop, R.string.fit_stretch};
        fit = (fit + 1) % FITS.length;
        view.setResizeMode(FITS[fit]);
        hud(ui.getString(names[fit]), true);
    }

    /** Only the button turns the picture upright; held either way round, horizontal stays horizontal. */
    private void turn(boolean upright) {
        vertical = upright;
        setRequestedOrientation(upright ? ActivityInfo.SCREEN_ORIENTATION_PORTRAIT : ActivityInfo.SCREEN_ORIENTATION_SENSOR_LANDSCAPE);
    }

    private void lock(boolean on) {
        locked = on;
        unlock.setVisibility(View.GONE);
        view.setUseController(!on);
        showTop(!on);
        if (!on) view.showController();
    }

    private void menu() {
        List<String> names = new ArrayList<>();
        List<Runnable> does = new ArrayList<>();
        names.add(ui.getString(R.string.sleep) + (sound.sleepAt > 0 ? " · " + Gestures.time(sound.sleepAt - System.currentTimeMillis()) : ""));
        does.add(this::sleepMenu);
        names.add(ui.getString(R.string.louder) + " · " + boost + " %");
        does.add(this::boostMenu);
        names.add(ui.getString(background ? R.string.background_on : R.string.background_off));
        does.add(() -> background = !background);
        if (req.optBoolean("mx")) {
            names.add(ui.getString(R.string.open_mx));
            does.add(() -> end(false, "mx"));
        }
        if (marks != null) {
            names.add(ui.getString(R.string.bookmarks) + (marks.list.length > 0 ? " · " + marks.list.length : ""));
            does.add(this::bookmarksSheet);
        }
        if (!offline) {
            names.add(ui.getString(R.string.page_player));
            does.add(this::fallBack);
        }
        new AlertDialog.Builder(ui).setItems(names.toArray(new String[0]), (d, i) -> does.get(i).run()).show();
    }

    private void sleepMenu() {
        int[] min = {0, 15, 30, 45, 60, 90};
        String[] names = new String[min.length + 1];
        names[0] = ui.getString(R.string.off);
        for (int i = 1; i < min.length; i++) names[i] = ui.getString(R.string.minutes, min[i]);
        names[min.length] = ui.getString(R.string.after_file);
        new AlertDialog.Builder(ui).setTitle(R.string.sleep).setItems(names, (d, i) -> {
            player.setPauseAtEndOfMediaItems(i == min.length);
            sleepIn(i < min.length ? min[i] * 60_000L : 0);
        }).show();
    }

    private void sleepIn(long ms) {
        sound.sleepIn(ms);
    }

    /** Skip lengths and the cap may be new. */
    private void soundChanged() {
        if (closed || view == null) return;
        if (subs != null) subs.style();
        Subtitles.style(view.getSubtitleView(), sound.store.now);
        if (sound.store.now.volumeCap < 1 && boost > 100) boost(100);
        String lengths = sound.skipMs(false) + "/" + sound.skipMs(true);
        if (lengths.equals(skips)) return;
        skips = lengths;
        view.setPlayer(null);
        view.setPlayer(sound.buttons(player));
    }

    // ---- bookmarks ----

    private void bookmark() {
        if (marks == null) return;
        long at = player.getCurrentPosition();
        marks.add(at, id -> {
            if (closed) return;
            saved.setText(id < 0 ? ui.getString(R.string.bookmark_failed)
                : ui.getString(R.string.bookmark_saved, Gestures.time(at)) + "  ·  " + ui.getString(R.string.undo));
            saved.setOnClickListener(id < 0 ? null : v -> {
                saved.setVisibility(View.GONE);
                marks.delete(id);
            });
            fade(saved, true);
            handler.removeCallbacks(hideSaved);
            handler.postDelayed(hideSaved, 5000);
        });
    }

    private void bookmarksSheet() {
        Sheet s = new Sheet(ui, R.string.bookmarks, () -> {
            marksSheet = null;
            sheet = null;
            barsAsControls();
        });
        open(s);
        marksSheet = s;
        fillBookmarks();
        marks.file(items.get(player.getCurrentMediaItemIndex()).optString("path")); // the page may have added some
    }

    private void fillBookmarks() {
        marksSheet.clear();
        if (marks.list.length == 0) marksSheet.note(ui.getString(R.string.no_bookmarks));
        for (Bookmarks.Mark m : marks.list) {
            String name = Gestures.time(m.atMs) + (m.note.isEmpty() || quiet ? "" : " · " + (m.note.length() > 40 ? m.note.substring(0, 40) + "…" : m.note));
            marksSheet.chips(null, new String[]{name, ui.getString(R.string.delete)}, -1, i -> {
                if (i == 1) marks.delete(m.id);
                else {
                    player.seekTo(m.atMs);
                    marksSheet.close();
                }
            });
        }
    }

    /** The list, and the marks on the seek line: the ad markers, which only draw. */
    private void marksChanged() {
        if (closed || view == null || marks == null) return;
        long[] at = new long[marks.list.length];
        for (int i = 0; i < at.length; i++) at[i] = marks.list[i].atMs;
        view.setExtraAdGroupMarkers(at, new boolean[at.length]);
        if (marksSheet != null) fillBookmarks();
    }

    // ---- subtitles ----

    /** The player's own subtitles, or the app's drawing of the server's tracks. */
    private void nativeSubs(boolean on) {
        player.setTrackSelectionParameters(player.getTrackSelectionParameters().buildUpon()
            .setTrackTypeDisabled(C.TRACK_TYPE_TEXT, !on || (!pictureSubs && "off".equals(subPref))).build());
        view.setShowSubtitleButton(on && !subs.listed());
        view.getSubtitleView().setVisibility(on ? View.VISIBLE : View.GONE);
    }

    private void subsListed() {
        if (closed) return;
        if (subs.listed() && !pictureSubs) nativeSubs(false);
        if (subsChanged != null) subsChanged.run();
    }

    private boolean hasPictureSubs() {
        for (Tracks.Group g : player.getCurrentTracks().getGroups()) {
            if (g.getType() != C.TRACK_TYPE_TEXT) continue;
            String m = g.getTrackFormat(0).sampleMimeType, was = g.getTrackFormat(0).codecs;
            for (String s : new String[]{m, was}) if (MimeTypes.APPLICATION_PGS.equals(s) || MimeTypes.APPLICATION_VOBSUB.equals(s) || MimeTypes.APPLICATION_DVBSUBS.equals(s)) return true;
        }
        return false;
    }

    private void chooseSubs(JSONObject track, boolean pictures) {
        pictureSubs = pictures;
        subPref = pictures ? "on" : track == null ? "off" : track.optString("lang").isEmpty() ? "on" : track.optString("lang");
        subs.choose(track);
        nativeSubs(pictures || (track != null && !subs.listed()));
    }

    // ---- the sound track ----

    /** The file's audio tracks, in the order the server counts them. */
    private List<Tracks.Group> soundTracks() {
        List<Tracks.Group> out = new ArrayList<>();
        for (Tracks.Group g : player.getCurrentTracks().getGroups()) if (g.getType() == C.TRACK_TYPE_AUDIO) out.add(g);
        return out;
    }

    /** Such as "Japanese · 5.1 · Commentary". */
    private String[] soundNames(List<Tracks.Group> list) {
        Locale in = chinese ? Locale.TRADITIONAL_CHINESE : Locale.ENGLISH;
        String[] names = new String[list.size()];
        for (int i = 0; i < names.length; i++) {
            Format f = list.get(i).getTrackFormat(0);
            String s = f.language == null || "und".equals(f.language) ? "" : Locale.forLanguageTag(f.language).getDisplayName(in);
            if (s.isEmpty()) s = ui.getString(R.string.track_n, i + 1);
            int n = f.channelCount;
            if (n > 0) s += " · " + (n == 1 ? ui.getString(R.string.mono) : n == 2 ? ui.getString(R.string.stereo)
                : n == 6 ? "5.1" : n == 8 ? "7.1" : ui.getString(R.string.channels_n, n));
            if (!quiet && f.label != null && !f.label.isEmpty()) s += " · " + f.label;
            names[i] = s;
        }
        return names;
    }

    /** The wished language is there but this phone can't decode it: the page plays that track. */
    private void wishedSound() {
        List<String> wish = player.getTrackSelectionParameters().preferredAudioLanguages;
        if (closed || offline || audioPick >= 0 || wish.isEmpty()) return;
        List<Tracks.Group> list = soundTracks();
        String want = Util.normalizeLanguageCode(wish.get(0));
        int found = -1;
        for (int i = 0; i < list.size(); i++) {
            Format f = list.get(i).getTrackFormat(0);
            if (f.language == null || !want.equals(Util.normalizeLanguageCode(f.language))) continue;
            if (list.get(i).isTrackSupported(0)) return;
            if (found < 0 || f.label == null || !f.label.toLowerCase(Locale.ROOT).contains("comment")) found = i;
        }
        if (found < 0) return;
        audioPick = found;
        fallBack();
    }

    private void chooseSound(int i) {
        List<Tracks.Group> list = soundTracks();
        if (i < 0 || i >= list.size()) return;
        Tracks.Group g = list.get(i);
        // A kept file has nobody to convert it.
        if (offline && !g.isTrackSupported(0)) {
            Toast.makeText(this, ui.getString(R.string.cannot_play), Toast.LENGTH_LONG).show();
            return;
        }
        String lang = g.getTrackFormat(0).language;
        audioPick = i;
        TrackSelectionParameters.Builder b = player.getTrackSelectionParameters().buildUpon()
            .setOverrideForType(new TrackSelectionOverride(g.getMediaTrackGroup(), 0));
        if (lang != null && !"und".equals(lang)) {
            b.setPreferredAudioLanguage(lang); // the next file of a series starts with it too
            getSharedPreferences("app", MODE_PRIVATE).edit().putString("audioLang", lang).apply();
            if (api != null) api.later("PUT", "/api/settings", "{\"audioLang\":" + JSONObject.quote(lang) + "}", null);
        }
        // A format this phone can't decode (DTS): the page plays the file, converted by the server.
        if (!g.isTrackSupported(0)) fallBack();
        else player.setTrackSelectionParameters(b.build());
    }

    private void subsSheet() {
        SubsSheet s = new SubsSheet(ui, subs, sound.store, hasPictureSubs(), pictureSubs, this::chooseSubs, new SubsSheet.Sounds() {
            @Override public String[] names() {
                return soundNames(soundTracks());
            }

            @Override public int playing() {
                List<Tracks.Group> list = soundTracks();
                for (int i = 0; i < list.size(); i++) if (list.get(i).isSelected()) return i;
                return -1;
            }

            @Override public void pick(int index) {
                chooseSound(index);
            }
        }, floatingToggle(), () -> {
            sheet = null;
            subsChanged = null;
            barsAsControls();
        });
        open(s.view);
        subsChanged = s::fill;
    }

    private Runnable floatingToggle() {
        return () -> {
            Overlay.want(this, !Overlay.wanted(this));
            if (subsChanged != null) subsChanged.run();
        };
    }

    @Override public long skipMs(boolean forward) {
        return sound.skipMs(forward);
    }

    private void boostMenu() {
        int[] levels = {100, 150, 200, 300};
        String[] names = {ui.getString(R.string.off), "150 %", "200 %", "300 %"};
        new AlertDialog.Builder(ui).setTitle(R.string.louder).setItems(names, (d, i) -> boost(levels[i])).show();
    }

    private void boost(int percent) {
        // Below a volume cap of 100 % there is no boost either.
        boost = sound.store.now.volumeCap < 1 ? 100 : Math.max(100, Math.min(300, percent));
        if (louder != null) {
            louder.release();
            louder = null;
        }
        int id = player.getAudioSessionId();
        if (boost == 100 || id == C.AUDIO_SESSION_ID_UNSET || id == 0) return;
        try {
            louder = new LoudnessEnhancer(id);
            louder.setTargetGain((int) Math.round(2000 * Math.log10(boost / 100.0))); // in hundredths of a dB
            louder.setEnabled(true);
        } catch (RuntimeException e) { // this phone has no such effect
            boost = 100;
        }
    }

    // ---- gestures ----

    @Override public long position() { return player.getCurrentPosition(); }
    @Override public long duration() { return Math.max(0, player.getDuration()); }
    @Override public boolean canSeek() { return player.isCurrentMediaItemSeekable() && player.getDuration() > 0; }
    @Override public boolean locked() { return locked; }

    @Override public void scrub(long ms) {
        if (!scrubbing) {
            scrubbing = true;
            resumeAfterScrub = player.getPlayWhenReady();
            player.setScrubbingModeEnabled(true);
        }
        player.seekTo(ms);
    }

    @Override public void seek(long ms) {
        player.seekTo(ms);
        cancelScrub();
    }

    private void cancelScrub() {
        if (!scrubbing) return;
        scrubbing = false;
        player.setScrubbingModeEnabled(false);
        player.setPlayWhenReady(resumeAfterScrub);
        tell();
    }

    @Override public void seekBy(long ms) {
        player.seekTo(Math.max(0, Math.min(Math.max(0, duration() - 1000), player.getCurrentPosition() + ms)));
        tell();
    }

    @Override public float volume() {
        return audio.getStreamVolume(AudioManager.STREAM_MUSIC) / (float) Math.max(1, audio.getStreamMaxVolume(AudioManager.STREAM_MUSIC));
    }

    @Override public void setVolume(float v) {
        try {
            audio.setStreamVolume(AudioManager.STREAM_MUSIC, Math.round(v * audio.getStreamMaxVolume(AudioManager.STREAM_MUSIC)), 0);
        } catch (SecurityException ignored) { } // Do Not Disturb
    }

    @Override public float brightness() {
        if (brightness >= 0) return brightness;
        return Math.min(1, Settings.System.getInt(getContentResolver(), Settings.System.SCREEN_BRIGHTNESS, 128) / 255f);
    }

    @Override public void setBrightness(float v) {
        brightness = v;
        WindowManager.LayoutParams p = getWindow().getAttributes();
        p.screenBrightness = Math.max(0.01f, v);
        getWindow().setAttributes(p);
    }

    @Override public void setZoom(float scale, float x, float y) {
        View v = view.getVideoSurfaceView();
        if (v == null) return;
        v.setScaleX(scale);
        v.setScaleY(scale);
        v.setTranslationX(x);
        v.setTranslationY(y);
    }

    @Override public void tap() {
        if (locked) {
            fade(unlock, true);
            handler.removeCallbacks(hideUnlock);
            handler.postDelayed(hideUnlock, 2500);
        } else if (view.isControllerFullyVisible()) view.hideController();
        else view.showController();
    }

    @Override public void togglePlay() {
        if (player.getPlayWhenReady()) player.pause();
        else player.play();
    }

    @Override public void fast(boolean on) {
        if (on) rate = player.getPlaybackParameters().speed;
        player.setPlaybackParameters(new PlaybackParameters(on ? 2 : rate));
    }

    @Override public String seconds(int n) { return ui.getString(R.string.seconds, n); }

    @Override public void hud(String text, boolean linger) {
        handler.removeCallbacks(hideHud);
        if (text != null) {
            hud.setText(text);
            fade(hud, true);
        }
        if (linger) handler.postDelayed(hideHud, 600);
    }

    // ---- coming and going ----

    @SuppressWarnings("deprecation")
    @Override public void onBackPressed() {
        if (sheet != null) sheet.close();
        else if (locked) tap();
        else close(false);
    }

    private void picture(boolean on) {
        player.setTrackSelectionParameters(player.getTrackSelectionParameters().buildUpon().setTrackTypeDisabled(C.TRACK_TYPE_VIDEO, !on).build());
    }

    @Override protected void onStart() {
        super.onStart();
        if (!closed && player != null) picture(true);
    }

    @Override protected void onStop() {
        super.onStop();
        if (closed || player == null) return;
        report(player.getCurrentMediaItemIndex(), player.getCurrentPosition(), false, false, "");
        if (background) picture(false); // only the sound is needed
        else player.pause();
    }

    @Override protected void onDestroy() {
        handler.removeCallbacksAndMessages(null);
        if (player != null) {
            close(false);
            if (louder != null) louder.release();
            gestures.destroy();
            view.setPlayer(null);
            sound.stop();
            player.release();
        }
        super.onDestroy();
    }
}
