package com.davidho.mediaexplorer;

import android.app.Notification;
import android.app.NotificationChannel;
import android.app.NotificationManager;
import android.app.PendingIntent;
import android.app.Service;
import android.content.Context;
import android.content.Intent;
import android.content.pm.ServiceInfo;
import android.graphics.Bitmap;
import android.graphics.drawable.Icon;
import android.media.MediaMetadata;
import android.media.session.MediaSession;
import android.media.session.PlaybackState;
import android.os.Build;
import android.os.Handler;
import android.os.IBinder;
import android.os.Looper;

/**
 * Keeps the app alive while something plays with the screen off, and shows the notification and lock
 * screen controls. The page does the playing; buttons are passed back to it.
 */
public class PlaybackService extends Service {
    /** The state to show, set by MainActivity before the service is started. */
    static final class Now {
        String title = "", artist = "";
        boolean playing;
        long positionMs, durationMs;
        float rate = 1f;
        Bitmap art;
    }

    interface Buttons {
        void press(String action, long positionMs);
    }

    static volatile Now now;
    static volatile Buttons buttons;
    static volatile Bitmap art; // of what the page last opened
    private static final String CHANNEL = "playback";
    private static final int ID = 1;
    /** How long after a pause the app is kept alive, so play on the lock screen still works. */
    private static final long KEEP_PAUSED_MS = 10 * 60_000;
    private static PlaybackService live; // main thread only
    private static boolean starting; // asked to start in the foreground, which must happen before it may stop
    private MediaSession session;
    private boolean foreground;
    private final Handler handler = new Handler(Looper.getMainLooper());
    private final Runnable letGo = () -> {
        stopForeground(STOP_FOREGROUND_DETACH); // the notification stays, but can be swiped away
        foreground = false;
    };

    static void update(Context c, Now n) {
        now = n;
        Intent i = new Intent(c, PlaybackService.class);
        if (n == null) {
            if (!starting) c.stopService(i); // else onStartCommand sees there is nothing to play and stops
            return;
        }
        if (live != null && (live.foreground || !n.playing)) {
            live.show(n);
            return;
        }
        try {
            if (n.playing) {
                c.startForegroundService(i);
                starting = true;
            }
            else c.startService(i);
        } catch (IllegalStateException e) {
            // Android refused a start from the background: playback goes on without the notification.
        }
    }

    private static void press(String action, long pos) {
        Buttons b = buttons;
        if (b != null) b.press(action, pos);
    }

    @Override public void onCreate() {
        NotificationChannel ch = new NotificationChannel(CHANNEL, getString(R.string.channel), NotificationManager.IMPORTANCE_LOW);
        ch.setShowBadge(false);
        getSystemService(NotificationManager.class).createNotificationChannel(ch);
        live = this;
        session = new MediaSession(this, "MediaExplorer");
        session.setCallback(new MediaSession.Callback() {
            @Override public void onPlay() { press("play", -1); }
            @Override public void onPause() { press("pause", -1); }
            @Override public void onSkipToNext() { press("next", -1); }
            @Override public void onSkipToPrevious() { press("prev", -1); }
            @Override public void onStop() { press("stop", -1); }
            @Override public void onSeekTo(long pos) { press("seek", pos); }
        });
        session.setActive(true);
    }

    @Override public int onStartCommand(Intent intent, int flags, int startId) {
        if (intent != null && intent.getAction() != null) press(intent.getAction(), -1);
        starting = false;
        Now n = now;
        // A foreground start demands a notification even when playback has just ended.
        show(n == null ? new Now() : n);
        if (n == null) {
            stopForeground(STOP_FOREGROUND_REMOVE);
            stopSelf();
        }
        return START_NOT_STICKY;
    }

    private PendingIntent action(String name) {
        Intent i = new Intent(this, PlaybackService.class).setAction(name);
        return PendingIntent.getService(this, name.hashCode(), i, PendingIntent.FLAG_IMMUTABLE);
    }

    private Notification.Action button(int icon, int label, String name) {
        return new Notification.Action.Builder(Icon.createWithResource(this, icon), getString(label), action(name)).build();
    }

    private void show(Now n) {
        session.setMetadata(new MediaMetadata.Builder()
            .putString(MediaMetadata.METADATA_KEY_TITLE, n.title)
            .putString(MediaMetadata.METADATA_KEY_ARTIST, n.artist)
            .putLong(MediaMetadata.METADATA_KEY_DURATION, n.durationMs > 0 ? n.durationMs : -1)
            .putBitmap(MediaMetadata.METADATA_KEY_ART, n.art)
            .build());
        session.setPlaybackState(new PlaybackState.Builder()
            .setActions(PlaybackState.ACTION_PLAY | PlaybackState.ACTION_PAUSE | PlaybackState.ACTION_PLAY_PAUSE | PlaybackState.ACTION_SEEK_TO
                | PlaybackState.ACTION_SKIP_TO_NEXT | PlaybackState.ACTION_SKIP_TO_PREVIOUS | PlaybackState.ACTION_STOP)
            .setState(n.playing ? PlaybackState.STATE_PLAYING : PlaybackState.STATE_PAUSED, n.positionMs, n.playing ? n.rate : 0f)
            .build());
        // The launcher's own intent brings the app forward as it was, with MX Player still on top if it is open.
        PendingIntent openApp = PendingIntent.getActivity(this, 0,
            getPackageManager().getLaunchIntentForPackage(getPackageName()), PendingIntent.FLAG_IMMUTABLE);
        Notification note = new Notification.Builder(this, CHANNEL)
            .setSmallIcon(R.drawable.ic_note).setColor(getColor(R.color.accent))
            .setContentTitle(n.title)
            .setContentText(n.artist)
            .setLargeIcon(n.art)
            .setContentIntent(openApp)
            .setDeleteIntent(action("stop"))
            .setVisibility(Notification.VISIBILITY_PUBLIC)
            .setOnlyAlertOnce(true)
            .setShowWhen(false)
            .setOngoing(n.playing)
            .addAction(button(android.R.drawable.ic_media_previous, R.string.prev, "prev"))
            .addAction(n.playing ? button(android.R.drawable.ic_media_pause, R.string.pause, "pause")
                : button(android.R.drawable.ic_media_play, R.string.play, "play"))
            .addAction(button(android.R.drawable.ic_media_next, R.string.next, "next"))
            .setStyle(new Notification.MediaStyle().setMediaSession(session.getSessionToken()).setShowActionsInCompactView(0, 1, 2))
            .build();
        try {
            if (Build.VERSION.SDK_INT >= 29) startForeground(ID, note, ServiceInfo.FOREGROUND_SERVICE_TYPE_MEDIA_PLAYBACK);
            else startForeground(ID, note);
            foreground = true;
        } catch (IllegalStateException e) {
            // Android refuses this from the background once the app was let go: just the notification then.
            getSystemService(NotificationManager.class).notify(ID, note);
        }
        handler.removeCallbacks(letGo);
        if (foreground && !n.playing) handler.postDelayed(letGo, KEEP_PAUSED_MS);
    }

    @Override public void onTaskRemoved(Intent rootIntent) {
        // The page that plays is gone with the app's window.
        now = null;
        OfflineAudio.stop();
        Overlay.hide();
        stopSelf();
    }

    @Override public void onDestroy() {
        live = null;
        starting = false;
        handler.removeCallbacks(letGo);
        session.release();
        getSystemService(NotificationManager.class).cancel(ID);
    }

    @Override public IBinder onBind(Intent intent) {
        return null;
    }
}
