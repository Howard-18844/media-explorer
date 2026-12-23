package com.davidho.mediaexplorer;

import android.content.Context;
import java.io.File;
import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.StandardCopyOption;
import java.util.ArrayList;
import java.util.List;
import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

/**
 * What is kept on the phone: a folder per work in the app's own space, with its files and a
 * work.json. Also the places reached while playing them, until the server has heard of them.
 */
final class Offline {
    private Offline() {}

    static final String QUEUED = "queued", PAUSED = "paused", DONE = "done", FAILED = "failed";

    static File root(Context c) {
        File dir = c.getExternalFilesDir("offline");
        if (dir == null) dir = new File(c.getFilesDir(), "offline");
        dir.mkdirs();
        try {
            new File(dir, ".nomedia").createNewFile(); // not for the gallery
        } catch (IOException ignored) { }
        return dir;
    }

    static File dir(Context c, String path) {
        return new File(root(c), KeepList.key(path));
    }

    static synchronized JSONObject read(File dir) {
        try {
            return new JSONObject(new String(Files.readAllBytes(new File(dir, "work.json").toPath()), StandardCharsets.UTF_8));
        } catch (IOException | JSONException e) {
            return null;
        }
    }

    static synchronized void write(File dir, JSONObject work) throws IOException {
        dir.mkdirs();
        File tmp = new File(dir, "work.json.part");
        Files.write(tmp.toPath(), work.toString().getBytes(StandardCharsets.UTF_8));
        Files.move(tmp.toPath(), new File(dir, "work.json").toPath(), StandardCopyOption.REPLACE_EXISTING);
    }

    /** For what the downloader finds out: a pause made meanwhile stays. */
    static synchronized void stateIfQueued(Context c, String path, String state, String error) {
        JSONObject w = read(dir(c, path));
        if (w != null && QUEUED.equals(w.optString("state"))) state(c, path, state, error);
    }

    /** The list of files made anew, keeping what was set on the work meanwhile. False when it was deleted. */
    static synchronized boolean replace(File dir, JSONObject made) throws IOException, JSONException {
        JSONObject old = read(dir);
        if (old == null) return false;
        write(dir, made.put("state", old.optString("state")).put("hidden", old.optBoolean("hidden")));
        return true;
    }

    /** Changes the state of a work, if it is still there. */
    static synchronized void state(Context c, String path, String state, String error) {
        File dir = dir(c, path);
        JSONObject w = read(dir);
        if (w == null) return;
        try {
            write(dir, w.put("state", state).put("error", error == null ? "" : error));
        } catch (IOException | JSONException ignored) { }
    }

    static List<JSONObject> all(Context c) {
        List<JSONObject> out = new ArrayList<>();
        File[] dirs = root(c).listFiles(File::isDirectory);
        if (dirs == null) return out;
        for (File d : dirs) {
            JSONObject w = read(d);
            if (w != null) out.add(w);
        }
        out.sort((a, b) -> Long.compare(a.optLong("added"), b.optLong("added")));
        return out;
    }

    /** Bytes of a work that are here. */
    static long here(Context c, JSONObject work) {
        File dir = dir(c, work.optString("path"));
        JSONArray files = work.optJSONArray("files");
        long n = 0;
        for (int i = 0; files != null && i < files.length(); i++) {
            String local = files.optJSONObject(i).optString("local");
            File f = new File(dir, local);
            n += f.exists() ? f.length() : new File(dir, local + ".part").length();
        }
        return n;
    }

    /** Takes away what an earlier version of a work left behind. */
    static synchronized void tidy(Context c, String path) {
        File dir = dir(c, path);
        JSONObject w = read(dir);
        JSONArray files = w == null ? null : w.optJSONArray("files");
        File[] there = dir.listFiles();
        if (files == null || there == null) return;
        java.util.Set<String> keep = new java.util.HashSet<>(java.util.Arrays.asList("work.json", "cover"));
        for (int i = 0; i < files.length(); i++) {
            JSONObject f = files.optJSONObject(i);
            keep.add(f.optString("local"));
            JSONArray subs = f.optJSONArray("subs");
            for (int k = 0; subs != null && k < subs.length(); k++) keep.add(subs.optJSONObject(k).optString("local"));
        }
        for (File f : there) if (!keep.contains(f.getName())) f.delete();
    }

    static synchronized void delete(Context c, String path) {
        File dir = dir(c, path);
        File[] files = dir.listFiles();
        for (int i = 0; files != null && i < files.length; i++) files[i].delete(); // only the app's own copies
        dir.delete();
    }

    static boolean hidden(Context c, String path) {
        JSONObject w = read(dir(c, path));
        return w != null && w.optBoolean("hidden");
    }

    /** The page's SFW and privacy switches: the works at these paths keep their title and cover to themselves. */
    static synchronized void hide(Context c, java.util.Set<String> paths) {
        for (JSONObject w : all(c)) {
            boolean on = paths.contains(w.optString("path"));
            if (on == w.optBoolean("hidden")) continue;
            try {
                write(dir(c, w.optString("path")), w.put("hidden", on));
            } catch (IOException | JSONException ignored) { }
        }
    }

    // ---- places ----

    static long place(Context c, String path) {
        JSONObject p = places(c).optJSONObject(path);
        return p == null ? 0 : p.optLong("resume");
    }

    private static JSONObject places(Context c) {
        try {
            return new JSONObject(c.getSharedPreferences("app", Context.MODE_PRIVATE).getString("places", "{}"));
        } catch (JSONException e) {
            return new JSONObject();
        }
    }

    static synchronized void keepPlace(Context c, String path, long position, long duration, boolean finished) {
        if (duration <= 0 || (!finished && position <= 0)) return;
        try {
            JSONObject all = places(c);
            all.put(path, new JSONObject().put("positionMs", finished ? duration : position).put("durationMs", duration).put("at", System.currentTimeMillis())
                .put("resume", finished || position < 10_000 || position > duration * 0.95 ? 0 : position).put("unsent", true));
            c.getSharedPreferences("app", Context.MODE_PRIVATE).edit().putString("places", all.toString()).apply();
        } catch (JSONException ignored) { }
    }

    /** Tells the server what it has not heard. It keeps what it has when that is newer. */
    static void send(Context c, Api api) {
        Context app = c.getApplicationContext();
        Api.IO.execute(() -> {
            JSONObject all = places(app);
            for (java.util.Iterator<String> it = all.keys(); it.hasNext(); ) {
                String path = it.next();
                JSONObject p = all.optJSONObject(path);
                if (p == null || !p.optBoolean("unsent")) continue;
                try {
                    api.call("PUT", "/api/progress", new JSONObject().put("path", path).put("positionMs", p.optLong("positionMs"))
                        .put("durationMs", p.optLong("durationMs")).put("at", p.optLong("at")).toString());
                } catch (Api.Failed e) {
                    // Only the server itself saying this place will never be taken lets it go. A redirect,
                    // a sign-in page or a proxy's answer says nothing about the place: it is kept.
                    if (!Rules.placeGone(e.status, e.body)) {
                        if (e.status < 400 || e.status == 401 || e.status == 403 || e.status >= 500) return;
                        continue; // this one waits (its drive is away); the others may go
                    }
                } catch (IOException | JSONException e) {
                    return; // no server
                }
                sent(app, path, p.optLong("at"));
            }
        });
    }

    private static synchronized void sent(Context c, String path, long at) {
        JSONObject all = places(c), p = all.optJSONObject(path);
        if (p == null || p.optLong("at") != at) return;
        p.remove("unsent");
        c.getSharedPreferences("app", Context.MODE_PRIVATE).edit().putString("places", all.toString()).apply();
    }
}
