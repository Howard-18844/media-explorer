package com.davidho.mediaexplorer;

import android.app.Notification;
import android.app.NotificationChannel;
import android.app.NotificationManager;
import android.app.PendingIntent;
import android.app.Service;
import android.content.Context;
import android.content.Intent;
import android.content.pm.ServiceInfo;
import android.graphics.drawable.Icon;
import android.net.ConnectivityManager;
import android.net.Network;
import android.net.NetworkCapabilities;
import android.net.wifi.WifiManager;
import android.os.Build;
import android.os.IBinder;
import android.os.PowerManager;
import android.os.SystemClock;
import android.webkit.CookieManager;
import java.io.File;
import java.io.FileOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;
import java.net.HttpURLConnection;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

/**
 * Fetches what was asked to be kept, one work after the other. A broken download goes on where it
 * stopped, every file is checked for its size, and by default it only runs on Wi-Fi. Without the
 * network it needs, a work stays queued and the service waits for it.
 */
public class DownloadService extends Service {
    private static final String CHANNEL = "downloads";
    private static final int ID = 2;
    private static volatile String current = ""; // the work being fetched
    private static volatile boolean stop; // the current one was paused or deleted
    private static volatile boolean waiting; // for a network
    private static final int RETRIES = 5;
    private static final long AWAKE_MS = 10 * 60_000; // renewed while bytes arrive
    private Thread worker; // guarded by this, as is lastStart
    private int lastStart;
    private volatile boolean over; // the service is ending: what is queued stays so
    private int tries; // broken off in a row, of the current work
    private ConnectivityManager.NetworkCallback network;

    private String say(int text, Object... with) {
        return Overlay.words(this).getString(text, with);
    }

    /** Asks for a work, or goes on with one. */
    static void keep(Context c, String path) {
        File dir = Offline.dir(c, path);
        JSONObject w = Offline.read(dir);
        try {
            if (w == null) w = new JSONObject().put("path", path).put("title", path.substring(path.lastIndexOf('/') + 1)).put("added", System.currentTimeMillis());
            // "refresh": the list of files is asked for again, in case the work changed.
            Offline.write(dir, w.put("state", Offline.QUEUED).put("error", "").put("refresh", true));
        } catch (IOException | JSONException e) {
            return;
        }
        run(c);
    }

    /** Goes on with what is queued, if anything is. Only for when the app is on screen. */
    static void goOn(Context c) {
        for (JSONObject w : Offline.all(c)) {
            if (Offline.QUEUED.equals(w.optString("state"))) {
                run(c);
                return;
            }
        }
    }

    static void run(Context c) {
        try {
            c.startForegroundService(new Intent(c, DownloadService.class));
        } catch (IllegalStateException ignored) { } // not from the background: next time the app is open
    }

    static void pause(Context c, String path) {
        Offline.state(c, path, Offline.PAUSED, "");
        if (path.equals(current)) stop = true;
        if (waiting) run(c); // to go on with the next one
    }

    static void delete(Context c, String path) {
        if (path.equals(current)) stop = true;
        Offline.delete(c, path);
        if (waiting) run(c);
    }

    static boolean wifiOnly(Context c) {
        return c.getSharedPreferences("app", MODE_PRIVATE).getBoolean("wifiOnly", true);
    }

    @Override public void onCreate() {
        super.onCreate();
        network = new ConnectivityManager.NetworkCallback() {
            @Override public void onCapabilitiesChanged(Network n, NetworkCapabilities caps) {
                wake();
            }
        };
        getSystemService(ConnectivityManager.class).registerDefaultNetworkCallback(network);
    }

    private synchronized void wake() {
        notifyAll();
    }

    @Override public int onStartCommand(Intent i, int flags, int startId) {
        String action = i == null ? null : i.getAction();
        if ("pause".equals(action) && !current.isEmpty()) {
            Offline.state(this, current, Offline.PAUSED, "");
            stop = true;
        }
        if ("cancel".equals(action) && !current.isEmpty()) {
            stop = true;
            Offline.delete(this, current);
        }
        synchronized (this) {
            lastStart = startId;
            try {
                foreground(note(say(R.string.downloading), null, 0, 0));
            } catch (IllegalStateException e) {
                // Android allows no more of this kind of service for now: next time the app is open.
                over = true;
                stopSelf();
                return START_NOT_STICKY;
            }
            if (worker == null) {
                worker = new Thread(this::work, "downloads");
                worker.start();
            }
            notifyAll(); // a waiting one looks again
        }
        return START_NOT_STICKY;
    }

    private void work() {
        String last = "";
        for (;;) {
            JSONObject next = null;
            synchronized (this) {
                if (over) return;
                for (JSONObject w : Offline.all(this)) {
                    if (Offline.QUEUED.equals(w.optString("state"))) {
                        next = w;
                        break;
                    }
                }
                if (next == null) {
                    worker = null;
                    current = "";
                    // False when another start is on its way: that one needs the service and its notification.
                    if (stopSelfResult(lastStart)) stopForeground(STOP_FOREGROUND_REMOVE);
                    return;
                }
                current = next.optString("path");
                stop = false;
            }
            next = Offline.read(Offline.dir(this, current)); // a pause may have come in between
            if (next == null || !Offline.QUEUED.equals(next.optString("state"))) continue;
            if (!current.equals(last)) tries = 0;
            last = current;
            String blocked = blocked();
            if (blocked != null) {
                await(blocked);
                continue;
            }
            try {
                Offline.stateIfQueued(this, current, Offline.QUEUED, "");
                fetch(next);
                if (!stop && !over) {
                    Offline.stateIfQueued(this, current, Offline.DONE, "");
                    Offline.tidy(this, current);
                }
            } catch (Stopped e) {
                // Paused, deleted, the service ends or the network went: the loop sees to it.
            } catch (Api.Failed e) {
                Offline.stateIfQueued(this, current, Offline.FAILED, say(e.status == 401 ? R.string.dl_signin : R.string.dl_server, e.status));
            } catch (Changed e) {
                Offline.stateIfQueued(this, current, Offline.FAILED, say(R.string.dl_broken));
            } catch (IOException e) {
                // Broke off. Without a network it waits; else a few more tries, as a network that
                // has just come back may not carry anything yet.
                if (stop || over || blocked() != null) continue;
                if (++tries > RETRIES) Offline.stateIfQueued(this, current, Offline.FAILED, say(R.string.dl_broken));
                else pauseFor(2000L * tries);
            } catch (JSONException | RuntimeException e) {
                Offline.stateIfQueued(this, current, Offline.FAILED, say(R.string.dl_broken));
            }
        }
    }

    /** Sleeps until the network changes or the user does something. */
    private void await(String why) {
        Offline.stateIfQueued(this, current, Offline.QUEUED, why);
        synchronized (this) {
            waiting = true;
            JSONObject w = Offline.read(Offline.dir(this, current));
            if (!over && !stop && w != null && Offline.QUEUED.equals(w.optString("state")) && blocked() != null) {
                notice(note(shownTitle(current, w.optString("title")), why, 0, 0));
                pauseFor(60_000);
            }
            waiting = false;
        }
    }

    private synchronized void pauseFor(long ms) {
        try {
            wait(ms);
        } catch (InterruptedException e) {
            over = true;
        }
    }

    /** The file is not the one that was listed: trying again would bring the same. Resume asks for the list anew. */
    private static final class Changed extends IOException { }

    /** Not a failure: it goes on when the reason is gone. */
    private static final class Stopped extends IOException { }

    /** Why nothing may be fetched now, or null. */
    private String blocked() {
        ConnectivityManager net = getSystemService(ConnectivityManager.class);
        NetworkCapabilities n = net.getNetworkCapabilities(net.getActiveNetwork());
        int why = Rules.blocked(n != null, n != null && n.hasTransport(NetworkCapabilities.TRANSPORT_WIFI),
            n != null && n.hasCapability(NetworkCapabilities.NET_CAPABILITY_NOT_METERED), wifiOnly(this));
        return why == 0 ? null : say(why == 1 ? R.string.dl_offline : R.string.dl_wifi);
    }

    private void check() throws Stopped {
        if (stop || over || blocked() != null) throw new Stopped();
    }

    private void fetch(JSONObject work) throws IOException, JSONException {
        check();
        String server = getSharedPreferences("app", MODE_PRIVATE).getString("server", null);
        if (server == null) throw new IOException("no server");
        Api api = new Api(server, CookieManager.getInstance().getCookie(server));
        String path = work.optString("path");
        File dir = Offline.dir(this, path);
        if (work.optBoolean("refresh")) {
            JSONObject made = KeepList.work(path, new JSONObject(api.call("GET", "/api/offline/manifest?path=" + Api.query(path), null)))
                .put("added", work.optLong("added")).put("state", Offline.QUEUED);
            if (stop || !Offline.replace(dir, made)) return;
            work = made;
        }
        JSONArray files = work.getJSONArray("files");
        long needed = work.optLong("size") - Offline.here(this, work);
        if (!KeepList.fits(dir.getUsableSpace(), needed)) {
            Offline.stateIfQueued(this, path, Offline.FAILED, say(R.string.dl_space, Math.max(1, needed >> 20)));
            stop = true;
            return;
        }
        cover(api, dir, work.optString("coverFrom"));
        String title = work.optString("title");
        long total = work.optLong("size"), done = 0;
        for (int i = 0; i < files.length(); i++) {
            JSONObject f = files.getJSONObject(i);
            file(api, f.getString("from"), new File(dir, f.getString("local")), f.getLong("size"), title, done, total);
            done += f.getLong("size");
            JSONArray subs = f.getJSONArray("subs");
            for (int k = 0; k < subs.length(); k++) {
                JSONObject s = subs.getJSONObject(k);
                File to = new File(dir, s.getString("local"));
                if (to.exists()) continue;
                check();
                try {
                    save(to, api.call("GET", s.getString("from"), null).getBytes("UTF-8"));
                } catch (Api.Failed ignored) { } // a subtitle that can't be read is no reason to give up
            }
        }
    }

    private static void save(File to, byte[] data) throws IOException {
        File part = new File(to.getPath() + ".part");
        try (OutputStream out = new FileOutputStream(part)) {
            out.write(data);
        }
        if (!part.renameTo(to)) throw new IOException("rename");
    }

    private void cover(Api api, File dir, String from) {
        File to = new File(dir, "cover"), part = new File(dir, "cover.part"); // never half a picture
        if (!from.startsWith("/") || to.exists()) return;
        try {
            for (int tries = 0; tries < 3; tries++) {
                HttpURLConnection c = api.open(from);
                try {
                    if (c.getResponseCode() == 200) {
                        try (InputStream in = c.getInputStream(); OutputStream out = new FileOutputStream(part)) {
                            copy(in, out);
                        }
                        part.renameTo(to);
                        return;
                    }
                    if (c.getResponseCode() != 202) return; // 202: being made
                } finally {
                    c.disconnect();
                }
                SystemClock.sleep(2000);
            }
        } catch (IOException e) {
            part.delete();
        }
    }

    private static void copy(InputStream in, OutputStream out) throws IOException {
        byte[] buf = new byte[1 << 16];
        for (int n; (n = in.read(buf)) > 0; ) out.write(buf, 0, n);
    }

    private void file(Api api, String from, File to, long size, String title, long before, long total) throws IOException {
        if (to.exists() && to.length() == size) return;
        if (size == 0) {
            save(to, new byte[0]); // nothing to ask for
            return;
        }
        File part = new File(to.getPath() + ".part"), tag = new File(part.getPath() + ".tag");
        check();
        if (part.length() != size) {
            PowerManager.WakeLock awake = getSystemService(PowerManager.class).newWakeLock(PowerManager.PARTIAL_WAKE_LOCK, "mediaexplorer:download");
            @SuppressWarnings("deprecation") // the other kinds work only with the app on screen
            WifiManager.WifiLock radio = getApplicationContext().getSystemService(WifiManager.class)
                .createWifiLock(WifiManager.WIFI_MODE_FULL_HIGH_PERF, "mediaexplorer:download");
            awake.setReferenceCounted(false);
            radio.setReferenceCounted(false);
            try {
                awake.acquire(AWAKE_MS);
                radio.acquire();
                receive(api, from, part, tag, size, title, before, total, awake);
            } finally {
                if (awake.isHeld()) awake.release();
                if (radio.isHeld()) radio.release();
            }
        }
        if (part.length() != size) { // the answer ended as it should, but is not the listed file
            part.delete();
            tag.delete();
            throw new Changed();
        }
        if (!part.renameTo(to)) throw new IOException("rename");
        tag.delete();
    }

    /** Goes on with a part only if the file is still the one it was begun from (If-Range). */
    private void receive(Api api, String from, File part, File tag, long size, String title, long before, long total,
                         PowerManager.WakeLock awake) throws IOException {
        String known = tag.exists() ? new String(Files.readAllBytes(tag.toPath()), StandardCharsets.UTF_8) : "";
        long at = known.isEmpty() ? 0 : KeepList.resume(part.length(), size);
        HttpURLConnection c = api.open(from);
        try {
            if (at > 0) {
                c.setRequestProperty("Range", "bytes=" + at + "-");
                c.setRequestProperty("If-Range", known);
            }
            int status = c.getResponseCode();
            if (status != 200 && status != 206 && status != 416) throw new Api.Failed(status);
            at = Rules.writeAt(status, c.getHeaderField("Content-Range"), at);
            if (at < 0) { // not the piece asked for: from the start next time
                part.delete();
                tag.delete();
                throw new IOException("range");
            }
            long whole = Rules.whole(status, c.getContentLengthLong(), c.getHeaderField("Content-Range"));
            if (whole >= 0 && whole != size) throw new Changed(); // before the part is touched
            if (at == 0) {
                part.delete(); // before the new tag: an old piece must never pass for the new file
                String v = Rules.validator(c.getHeaderField("ETag"), c.getHeaderField("Last-Modified"));
                if (v.isEmpty()) tag.delete();
                else save(tag, v.getBytes(StandardCharsets.UTF_8));
            }
            long said = 0;
            try (InputStream in = c.getInputStream(); OutputStream out = new FileOutputStream(part, at > 0)) {
                byte[] buf = new byte[1 << 16];
                for (int n; (n = in.read(buf)) > 0; ) {
                    out.write(buf, 0, n);
                    at += n;
                    tries = 0;
                    if (SystemClock.elapsedRealtime() - said > 700) {
                        said = SystemClock.elapsedRealtime();
                        check();
                        awake.acquire(AWAKE_MS);
                        notice(note(shownTitle(current, title), null, before + at, total));
                    }
                }
            }
        } finally {
            c.disconnect();
        }
    }

    private String shownTitle(String path, String title) {
        JSONObject w = Offline.read(Offline.dir(this, path));
        return w != null && w.optBoolean("hidden") ? say(R.string.hidden_title) : title;
    }

    private Notification.Action button(int text, String action) {
        PendingIntent p = PendingIntent.getService(this, action.hashCode(), new Intent(this, DownloadService.class).setAction(action), PendingIntent.FLAG_IMMUTABLE);
        return new Notification.Action.Builder(Icon.createWithResource(this, R.drawable.ic_note), say(text), p).build();
    }

    private Notification note(String title, String text, long done, long total) {
        NotificationManager m = getSystemService(NotificationManager.class);
        m.createNotificationChannel(new NotificationChannel(CHANNEL, say(R.string.downloads), NotificationManager.IMPORTANCE_LOW));
        Notification.Builder b = new Notification.Builder(this, CHANNEL)
            .setSmallIcon(R.drawable.ic_note).setColor(getColor(R.color.accent))
            .setContentTitle(title)
            .setContentText(text)
            .setOnlyAlertOnce(true).setOngoing(true)
            .setContentIntent(PendingIntent.getActivity(this, 0, new Intent(this, OfflineActivity.class), PendingIntent.FLAG_IMMUTABLE))
            .addAction(button(R.string.pause, "pause"))
            .addAction(button(R.string.cancel, "cancel"));
        if (text == null) b.setProgress(1000, total > 0 ? (int) (done * 1000 / total) : 0, total <= 0);
        return b.build();
    }

    private void foreground(Notification note) {
        if (Build.VERSION.SDK_INT >= 29) startForeground(ID, note, ServiceInfo.FOREGROUND_SERVICE_TYPE_DATA_SYNC);
        else startForeground(ID, note);
    }

    private void notice(Notification note) {
        getSystemService(NotificationManager.class).notify(ID, note);
    }

    /** Android 15 lets this kind of service run for some hours only; it goes on when the app is next open. */
    @Override public void onTimeout(int startId, int type) {
        over = true;
        wake();
        stopForeground(STOP_FOREGROUND_REMOVE);
        stopSelf();
    }

    @Override public void onDestroy() {
        over = true;
        waiting = false;
        wake();
        getSystemService(ConnectivityManager.class).unregisterNetworkCallback(network);
        super.onDestroy();
    }

    @Override public IBinder onBind(Intent intent) {
        return null;
    }
}
