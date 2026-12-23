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
import android.net.NetworkCapabilities;
import android.os.Build;
import android.os.IBinder;
import android.os.SystemClock;
import android.webkit.CookieManager;
import java.io.File;
import java.io.FileOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;
import java.net.HttpURLConnection;
import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

/**
 * Fetches what was asked to be kept, one work after the other. A broken download goes on where it
 * stopped, every file is checked for its size, and by default it only runs on Wi-Fi.
 */
public class DownloadService extends Service {
    private static final String CHANNEL = "downloads";
    private static final int ID = 2;
    private static volatile String current = ""; // the work being fetched
    private static volatile boolean stop; // the current one was paused or deleted
    private Thread worker;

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

    static void run(Context c) {
        try {
            c.startForegroundService(new Intent(c, DownloadService.class));
        } catch (IllegalStateException ignored) { } // not from the background: next time the app is open
    }

    static void pause(Context c, String path) {
        Offline.state(c, path, Offline.PAUSED, "");
        if (path.equals(current)) stop = true;
    }

    static void delete(Context c, String path) {
        if (path.equals(current)) stop = true;
        Offline.delete(c, path);
    }

    static boolean wifiOnly(Context c) {
        return c.getSharedPreferences("app", MODE_PRIVATE).getBoolean("wifiOnly", true);
    }

    @Override public int onStartCommand(Intent i, int flags, int startId) {
        String action = i == null ? null : i.getAction();
        if ("pause".equals(action) && !current.isEmpty()) pause(this, current);
        if ("cancel".equals(action) && !current.isEmpty()) delete(this, current);
        show(say(R.string.downloading), 0, 0);
        synchronized (this) {
            if (worker == null) {
                worker = new Thread(this::work, "downloads");
                worker.start();
            }
        }
        return START_NOT_STICKY;
    }

    private void work() {
        for (;;) {
            JSONObject next = null;
            synchronized (this) {
                for (JSONObject w : Offline.all(this)) {
                    if (Offline.QUEUED.equals(w.optString("state"))) {
                        next = w;
                        break;
                    }
                }
                if (next == null) {
                    worker = null;
                    current = "";
                    stopForeground(STOP_FOREGROUND_REMOVE);
                    stopSelf();
                    return;
                }
            }
            current = next.optString("path");
            stop = false;
            try {
                fetch(next);
                if (!stop) {
                    Offline.state(this, current, Offline.DONE, "");
                    Offline.tidy(this, current);
                }
            } catch (Stopped e) {
                if (!stop) Offline.state(this, current, Offline.PAUSED, e.getMessage());
            } catch (Api.Failed e) {
                Offline.state(this, current, Offline.FAILED, say(e.status == 401 ? R.string.dl_signin : R.string.dl_server, e.status));
            } catch (IOException | JSONException | RuntimeException e) {
                Offline.state(this, current, Offline.FAILED, say(R.string.dl_broken));
            }
        }
    }

    /** Not a failure: it goes on when the reason is gone. */
    private static final class Stopped extends IOException {
        Stopped(String why) {
            super(why);
        }
    }

    private void check() throws Stopped {
        if (stop) throw new Stopped("");
        ConnectivityManager net = getSystemService(ConnectivityManager.class);
        NetworkCapabilities n = net.getNetworkCapabilities(net.getActiveNetwork());
        if (n == null) throw new Stopped(say(R.string.dl_offline));
        if (wifiOnly(this) && !n.hasTransport(NetworkCapabilities.TRANSPORT_WIFI) && !n.hasCapability(NetworkCapabilities.NET_CAPABILITY_NOT_METERED))
            throw new Stopped(say(R.string.dl_wifi));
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
            if (stop) return;
            Offline.write(dir, made);
            work = made;
        }
        JSONArray files = work.getJSONArray("files");
        long needed = work.optLong("size") - Offline.here(this, work);
        if (!KeepList.fits(dir.getUsableSpace(), needed)) {
            Offline.state(this, path, Offline.FAILED, say(R.string.dl_space, Math.max(1, needed >> 20)));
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
        File to = new File(dir, "cover");
        if (!from.startsWith("/") || to.exists()) return;
        try {
            for (int tries = 0; tries < 3; tries++) {
                HttpURLConnection c = api.open(from);
                try {
                    if (c.getResponseCode() == 200) {
                        try (InputStream in = c.getInputStream(); OutputStream out = new FileOutputStream(to)) {
                            copy(in, out);
                        }
                        return;
                    }
                    if (c.getResponseCode() != 202) return; // 202: being made
                } finally {
                    c.disconnect();
                }
                SystemClock.sleep(2000);
            }
        } catch (IOException e) {
            to.delete(); // half a picture
        }
    }

    private static void copy(InputStream in, OutputStream out) throws IOException {
        byte[] buf = new byte[1 << 16];
        for (int n; (n = in.read(buf)) > 0; ) out.write(buf, 0, n);
    }

    private void file(Api api, String from, File to, long size, String title, long before, long total) throws IOException {
        if (to.exists() && to.length() == size) return;
        File part = new File(to.getPath() + ".part");
        long at = KeepList.resume(part.length(), size);
        check();
        if (part.length() != size) {
            HttpURLConnection c = api.open(from);
            try {
                if (at > 0) c.setRequestProperty("Range", "bytes=" + at + "-");
                int status = c.getResponseCode();
                if (status != 200 && status != 206) throw new Api.Failed(status);
                if (status == 200) at = 0; // the whole file again
                long said = 0;
                try (InputStream in = c.getInputStream(); OutputStream out = new FileOutputStream(part, at > 0)) {
                    byte[] buf = new byte[1 << 16];
                    for (int n; (n = in.read(buf)) > 0; ) {
                        out.write(buf, 0, n);
                        at += n;
                        if (SystemClock.elapsedRealtime() - said > 700) {
                            said = SystemClock.elapsedRealtime();
                            check();
                            show(title, before + at, total);
                        }
                    }
                }
            } finally {
                c.disconnect();
            }
        }
        if (part.length() != size) {
            if (part.length() > size) part.delete(); // the file changed on the server
            throw new Stopped(say(R.string.dl_broken));
        }
        if (!part.renameTo(to)) throw new IOException("rename");
    }

    private Notification.Action button(int text, String action) {
        PendingIntent p = PendingIntent.getService(this, action.hashCode(), new Intent(this, DownloadService.class).setAction(action), PendingIntent.FLAG_IMMUTABLE);
        return new Notification.Action.Builder(Icon.createWithResource(this, R.drawable.ic_note), say(text), p).build();
    }

    private void show(String title, long done, long total) {
        NotificationManager m = getSystemService(NotificationManager.class);
        m.createNotificationChannel(new NotificationChannel(CHANNEL, say(R.string.downloads), NotificationManager.IMPORTANCE_LOW));
        Notification note = new Notification.Builder(this, CHANNEL)
            .setSmallIcon(R.drawable.ic_note).setColor(getColor(R.color.accent))
            .setContentTitle(title)
            .setProgress(1000, total > 0 ? (int) (done * 1000 / total) : 0, total <= 0)
            .setOnlyAlertOnce(true).setOngoing(true)
            .setContentIntent(PendingIntent.getActivity(this, 0, new Intent(this, OfflineActivity.class), PendingIntent.FLAG_IMMUTABLE))
            .addAction(button(R.string.pause, "pause"))
            .addAction(button(R.string.cancel, "cancel"))
            .build();
        if (Build.VERSION.SDK_INT >= 29) startForeground(ID, note, ServiceInfo.FOREGROUND_SERVICE_TYPE_DATA_SYNC);
        else startForeground(ID, note);
    }

    /** Android 15 lets this kind of service run for some hours only. */
    @Override public void onTimeout(int startId, int type) {
        if (!current.isEmpty()) pause(this, current);
        stopSelf();
    }

    @Override public IBinder onBind(Intent intent) {
        return null;
    }
}
