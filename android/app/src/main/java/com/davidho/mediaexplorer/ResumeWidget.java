package com.davidho.mediaexplorer;

import android.app.PendingIntent;
import android.appwidget.AppWidgetManager;
import android.appwidget.AppWidgetProvider;
import android.content.ComponentName;
import android.content.Context;
import android.content.Intent;
import android.content.SharedPreferences;
import android.content.res.Configuration;
import android.graphics.Bitmap;
import android.graphics.BitmapFactory;
import android.graphics.BitmapShader;
import android.graphics.Canvas;
import android.graphics.Matrix;
import android.graphics.Paint;
import android.graphics.Shader;
import android.os.Build;
import android.os.Bundle;
import android.util.SizeF;
import android.view.View;
import android.webkit.CookieManager;
import android.widget.RemoteViews;
import java.io.ByteArrayOutputStream;
import java.io.File;
import java.io.FileOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;
import java.net.HttpURLConnection;
import java.util.Locale;
import java.util.Map;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONTokener;

/**
 * The home screen widget: what was playing last, with "Resume", and "Surprise me". It asks the server
 * only for the list of what is in progress and one cover, and shows what it had when it gets no answer.
 */
public class ResumeWidget extends AppWidgetProvider {
    private static final String REFRESH = "com.davidho.mediaexplorer.REFRESH_WIDGET";
    /** The extra of MainActivity's intent: a place in the page, as "#/…". */
    static final String LINK = "link";
    private static final int TIMEOUT_MS = 4000; // a broadcast may not take long
    private static final int TALL_DP = 130;     // two rows of the home screen
    private static final ExecutorService IO = Executors.newSingleThreadExecutor();

    // What the last answer was.
    private static final String NEW = "", OK = "ok", AWAY = "away", SIGNED_OUT = "signedout";

    @Override public void onReceive(Context c, Intent i) {
        if (REFRESH.equals(i.getAction())) fetch(c);
        else super.onReceive(c, i);
    }

    @Override public void onUpdate(Context c, AppWidgetManager m, int[] ids) {
        draw(c);
        fetch(c);
    }

    @Override public void onAppWidgetOptionsChanged(Context c, AppWidgetManager m, int id, Bundle options) {
        draw(c); // another size: nothing to ask the server
    }

    @Override public void onDisabled(Context c) {
        cache(c).edit().remove("state").remove("list").remove("coverOf").apply();
        cover(c).delete();
    }

    private static SharedPreferences cache(Context c) {
        return c.getSharedPreferences("widget", Context.MODE_PRIVATE);
    }

    private static File cover(Context c) {
        return new File(c.getFilesDir(), "widget-cover");
    }

    private static int[] ids(Context c) {
        return AppWidgetManager.getInstance(c).getAppWidgetIds(new ComponentName(c, ResumeWidget.class));
    }

    /**
     * What the open page says of itself, as evaluateJavascript hands it back: [SFW mode, language].
     * Only the page knows them, so they are noted when the app is left.
     */
    static void seen(Context c, String server, String result) {
        try {
            JSONArray a = new JSONArray((String) new JSONTokener(result).nextValue());
            cache(c).edit().putBoolean("sfw", "1".equals(a.optString(0))).putString("sfwFor", owner(server))
                .putString("lang", a.optString(1).startsWith("zh") ? "zh" : "en").apply();
        } catch (JSONException | ClassCastException ignored) { }
    }

    private static String owner(String server) {
        try {
            return WidgetData.owner(server, server == null ? null : CookieManager.getInstance().getCookie(server));
        } catch (RuntimeException e) { // no web view on the phone right now
            return null;
        }
    }

    private static boolean hidden(Context c, String server) {
        SharedPreferences p = cache(c);
        return WidgetData.hidden(p.getBoolean("sfw", false), p.getString("sfwFor", null), owner(server));
    }

    /** Asks the server again and redraws, when the widget is on the home screen. */
    static void update(Context c) {
        if (ids(c).length > 0) c.sendBroadcast(new Intent(c, ResumeWidget.class).setAction(REFRESH));
    }

    private void fetch(Context context) {
        Context c = context.getApplicationContext();
        String server = c.getSharedPreferences("app", Context.MODE_PRIVATE).getString("server", null);
        PendingResult done = goAsync();
        IO.execute(() -> {
            try {
                draw(c); // SFW mode or the language may just have changed: not after the answer
                ask(c, server);
                draw(c);
            } finally {
                if (done != null) done.finish();
            }
        });
    }

    private static void ask(Context c, String server) {
        SharedPreferences p = cache(c);
        // What was kept of another server is not shown for this one.
        if (server == null || !server.equals(p.getString("server", server))) forget(c);
        if (server == null) {
            p.edit().putString("state", SIGNED_OUT).apply();
            return;
        }
        try {
            String cookie = CookieManager.getInstance().getCookie(server);
            if (cookie == null) {
                signedOut(c, server);
                return;
            }
            Api api = new Api(server, cookie);
            String list = new String(get(api, "/api/continue?limit=20"), "UTF-8");
            WidgetData.Item item = WidgetData.first(list);
            p.edit().putString("server", server).putString("state", OK).putString("list", list).apply();
            String thumb = item == null || hidden(c, server) ? "" : item.thumb;
            if (thumb.equals(p.getString("coverOf", "")) && cover(c).exists()) return;
            cover(c).delete();
            p.edit().remove("coverOf").apply();
            if (!thumb.startsWith("/api/")) return;
            try (OutputStream o = new FileOutputStream(cover(c))) {
                o.write(get(api, thumb + "&v=256"));
                p.edit().putString("coverOf", thumb).apply();
            } catch (IOException e) {
                cover(c).delete(); // not made yet: asked again next time
            }
        } catch (Api.Failed e) {
            if (e.status == 401) signedOut(c, server);
            else p.edit().putString("state", AWAY).apply();
        } catch (IOException | JSONException | RuntimeException e) {
            p.edit().putString("state", AWAY).apply();
        }
    }

    private static void signedOut(Context c, String server) {
        forget(c);
        cache(c).edit().putString("server", server).putString("state", SIGNED_OUT).apply();
    }

    private static void forget(Context c) {
        cache(c).edit().remove("list").remove("coverOf").remove("server").remove("state")
            .remove("sfw").remove("sfwFor").apply();
        cover(c).delete();
    }

    private static byte[] get(Api api, String path) throws IOException {
        HttpURLConnection c = api.open(path);
        c.setConnectTimeout(TIMEOUT_MS);
        c.setReadTimeout(TIMEOUT_MS);
        c.setRequestProperty("Connection", "close"); // one left open to a server since restarted would read as "away"
        try {
            if (c.getResponseCode() != 200) throw new Api.Failed(c.getResponseCode());
            try (InputStream in = c.getInputStream()) {
                ByteArrayOutputStream out = new ByteArrayOutputStream();
                byte[] buf = new byte[8192];
                for (int n; (n = in.read(buf)) > 0; ) out.write(buf, 0, n);
                return out.toByteArray();
            }
        } finally {
            c.disconnect();
        }
    }

    // ---- drawing ----

    /** Every widget, from what is kept: nothing is asked here. */
    private static synchronized void draw(Context c) {
        AppWidgetManager m = AppWidgetManager.getInstance(c);
        for (int id : ids(c)) {
            RemoteViews views;
            if (Build.VERSION.SDK_INT >= 31) {
                views = new RemoteViews(Map.of(new SizeF(180, 40), views(c, R.layout.widget_small),
                    new SizeF(180, TALL_DP), views(c, R.layout.widget_tall)));
            } else {
                // Upright the widget is as high as its "max height".
                int h = m.getAppWidgetOptions(id).getInt(AppWidgetManager.OPTION_APPWIDGET_MAX_HEIGHT);
                views = views(c, h >= TALL_DP ? R.layout.widget_tall : R.layout.widget_small);
            }
            m.updateAppWidget(id, views);
        }
    }

    /** The app's own language when it has said one, else the phone's. */
    private static Context words(Context c) {
        String lang = cache(c).getString("lang", c.getSharedPreferences("app", Context.MODE_PRIVATE).getString("lang", null));
        if (lang == null) return c;
        Configuration config = new Configuration(c.getResources().getConfiguration());
        config.setLocale("zh".equals(lang) ? Locale.TRADITIONAL_CHINESE : Locale.ENGLISH);
        return c.createConfigurationContext(config);
    }

    private static RemoteViews views(Context c, int layout) {
        SharedPreferences p = cache(c);
        Context words = words(c);
        String state = p.getString("state", NEW);
        WidgetData.Item item = null;
        try {
            item = WidgetData.first(p.getString("list", "[]"));
        } catch (JSONException ignored) { }
        boolean tall = layout == R.layout.widget_tall;
        String server = c.getSharedPreferences("app", Context.MODE_PRIVATE).getString("server", null);
        boolean unread = !WidgetData.known(p.getString("sfwFor", null), owner(server));
        boolean hide = hidden(c, server), away = AWAY.equals(state), out = SIGNED_OUT.equals(state);

        RemoteViews v = new RemoteViews(c.getPackageName(), layout);
        String title, line = "", file = "";
        if (out) {
            title = words.getString(R.string.widget_signed_out);
            line = words.getString(R.string.widget_open);
        } else if (item != null) {
            title = words.getString(R.string.hidden_title);
            if (!hide) {
                title = item.title;
                file = item.file;
            }
            line = away ? words.getString(R.string.widget_away)
                : unread ? words.getString(R.string.widget_unread)
                : item.offline ? words.getString(R.string.widget_offline)
                : words.getString(R.string.widget_left, WidgetData.time(item.leftMs));
        } else if (away) {
            title = words.getString(R.string.widget_away);
        } else if (OK.equals(state)) {
            title = words.getString(R.string.widget_nothing);
        } else {
            title = words.getString(R.string.app_name);
        }
        v.setTextViewText(R.id.widget_title, title);
        show(v, R.id.widget_line, !line.isEmpty());
        v.setTextViewText(R.id.widget_line, line);
        if (tall) {
            show(v, R.id.widget_file, !file.isEmpty());
            v.setTextViewText(R.id.widget_file, file);
            v.setTextViewText(R.id.widget_resume_text, words.getString(R.string.resume));
            v.setTextViewText(R.id.widget_surprise_text, words.getString(R.string.widget_surprise));
        }
        show(v, R.id.widget_progress, item != null);
        if (item != null) v.setProgressBar(R.id.widget_progress, 100, item.percent, false);

        Bitmap art = item != null && !hide && item.thumb.equals(p.getString("coverOf", null)) ? rounded(c, cover(c)) : null;
        show(v, R.id.widget_art, art != null);
        show(v, R.id.widget_no_art, art == null);
        if (art != null) v.setImageViewBitmap(R.id.widget_art, art);

        show(v, R.id.widget_resume, item != null);
        show(v, R.id.widget_surprise, !out);
        show(v, R.id.widget_dim, away && item != null);

        v.setContentDescription(R.id.widget_resume, words.getString(R.string.resume));
        v.setContentDescription(R.id.widget_surprise, words.getString(R.string.widget_surprise));
        v.setContentDescription(R.id.widget_refresh, words.getString(R.string.widget_refresh));

        PendingIntent app = open(c, 1, null);
        v.setOnClickPendingIntent(R.id.widget_root, app);
        PendingIntent work = item == null ? app : open(c, 2, item.link);
        v.setOnClickPendingIntent(R.id.widget_cover, work);
        v.setOnClickPendingIntent(R.id.widget_text, work);
        v.setOnClickPendingIntent(R.id.widget_resume, work);
        v.setOnClickPendingIntent(R.id.widget_surprise, open(c, 3, WidgetData.SURPRISE));
        v.setOnClickPendingIntent(R.id.widget_refresh, PendingIntent.getBroadcast(c, 0,
            new Intent(c, ResumeWidget.class).setAction(REFRESH), PendingIntent.FLAG_IMMUTABLE));
        return v;
    }

    private static void show(RemoteViews v, int id, boolean on) {
        v.setViewVisibility(id, on ? View.VISIBLE : View.GONE);
    }

    private static PendingIntent open(Context c, int request, String link) {
        // The launcher's own intent, also with a link: the app's task is then the same one however it was
        // started, so a plain tap brings it forward as it was, a playing video too.
        Intent i = c.getPackageManager().getLaunchIntentForPackage(c.getPackageName());
        if (link != null) {
            // A place in the page: whatever lies over it is closed, and there is never a second window.
            i.putExtra(LINK, link).addFlags(Intent.FLAG_ACTIVITY_CLEAR_TOP | Intent.FLAG_ACTIVITY_SINGLE_TOP);
        }
        return PendingIntent.getActivity(c, request, i, PendingIntent.FLAG_IMMUTABLE | PendingIntent.FLAG_UPDATE_CURRENT);
    }

    /** The cover cut square with round corners; RemoteViews cannot clip on older phones. */
    private static Bitmap rounded(Context c, File file) {
        Bitmap b = BitmapFactory.decodeFile(file.getPath());
        if (b == null) return null;
        int side = Math.min(256, Math.min(b.getWidth(), b.getHeight()));
        Bitmap out = Bitmap.createBitmap(side, side, Bitmap.Config.ARGB_8888);
        Paint paint = new Paint(Paint.ANTI_ALIAS_FLAG | Paint.FILTER_BITMAP_FLAG);
        BitmapShader shader = new BitmapShader(b, Shader.TileMode.CLAMP, Shader.TileMode.CLAMP);
        float scale = side / (float) Math.min(b.getWidth(), b.getHeight());
        Matrix m = new Matrix();
        m.setScale(scale, scale);
        m.postTranslate((side - b.getWidth() * scale) / 2, (side - b.getHeight() * scale) / 2);
        shader.setLocalMatrix(m);
        paint.setShader(shader);
        new Canvas(out).drawRoundRect(0, 0, side, side, side * 0.14f, side * 0.14f, paint);
        return out;
    }
}
