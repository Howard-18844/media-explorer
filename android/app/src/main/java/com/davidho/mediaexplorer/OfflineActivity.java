package com.davidho.mediaexplorer;

import android.app.Activity;
import android.app.AlertDialog;
import android.content.Context;
import android.content.res.Configuration;
import android.content.res.ColorStateList;
import android.graphics.Bitmap;
import android.graphics.BitmapFactory;
import android.graphics.Typeface;
import android.net.Uri;
import android.os.Bundle;
import android.text.format.Formatter;
import android.view.ContextThemeWrapper;
import android.view.Gravity;
import android.view.View;
import android.view.ViewGroup;
import android.widget.ImageView;
import android.widget.LinearLayout;
import android.widget.ProgressBar;
import android.widget.ScrollView;
import android.widget.TextView;
import android.widget.Toast;
import android.webkit.CookieManager;
import java.io.File;
import java.util.ArrayList;
import java.util.HashMap;
import java.util.List;
import java.util.Locale;
import java.util.Map;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

/** "On this phone": what is kept here, playable without the server. */
public class OfflineActivity extends Activity {
    private Context ui;
    private LinearLayout list, bar;
    private ImageView barPlay;
    private TextView barTitle;
    // What changes while a work downloads, by its path; the rest of a card stays as drawn.
    private final Map<String, TextView> amounts = new HashMap<>();
    private final Map<String, ProgressBar> bars = new HashMap<>();
    private final Map<String, Bitmap> covers = new HashMap<>(); // decoded once, at card size
    private final ExecutorService pictures = Executors.newSingleThreadExecutor();
    private final Runnable again = new Runnable() {
        @Override public void run() {
            fill();
            Api.MAIN.postDelayed(this, 2000);
        }
    };

    @Override protected void onCreate(Bundle saved) {
        super.onCreate(saved);
        Configuration config = new Configuration();
        config.setLocale("zh".equals(getSharedPreferences("app", MODE_PRIVATE).getString("lang", "en")) ? Locale.TRADITIONAL_CHINESE : Locale.ENGLISH);
        ContextThemeWrapper words = new ContextThemeWrapper(this, R.style.AppTheme);
        words.applyOverrideConfiguration(config);
        ui = words;

        LinearLayout page = new LinearLayout(ui);
        page.setOrientation(LinearLayout.VERTICAL);
        page.setFitsSystemWindows(true);
        ScrollView scroll = new ScrollView(ui);
        list = new LinearLayout(ui);
        list.setOrientation(LinearLayout.VERTICAL);
        list.setPadding(dp(16), dp(12), dp(16), dp(12));
        scroll.addView(list);
        page.addView(scroll, new LinearLayout.LayoutParams(-1, 0, 1));

        bar = new LinearLayout(ui);
        bar.setOrientation(LinearLayout.VERTICAL);
        bar.setPadding(dp(16), dp(8), dp(16), dp(8));
        bar.setBackgroundColor(getColor(R.color.raised));
        LinearLayout row = new LinearLayout(ui);
        row.setGravity(Gravity.CENTER_VERTICAL);
        barTitle = text("", 14, R.color.text);
        barTitle.setSingleLine();
        barTitle.setEllipsize(android.text.TextUtils.TruncateAt.END);
        row.addView(barTitle, new LinearLayout.LayoutParams(0, -2, 1));
        icon(row, R.drawable.ic_skip_back, R.string.skip_back, () -> audio("back"));
        barPlay = icon(row, R.drawable.ic_pause, R.string.pause, () -> audio("toggle"));
        icon(row, R.drawable.ic_skip_forward, R.string.skip_forward, () -> audio("forward"));
        icon(row, R.drawable.ic_next, R.string.next, () -> audio("next"));
        icon(row, R.drawable.ic_close, R.string.close, OfflineAudio::stop);
        bar.addView(row);
        page.addView(bar);
        setContentView(page);
    }

    @Override protected void onDestroy() {
        pictures.shutdownNow();
        super.onDestroy();
    }

    private static void audio(String action) {
        if (OfflineAudio.live != null) OfflineAudio.live.button(action, 0);
    }

    @Override protected void onStart() {
        super.onStart();
        OfflineAudio.changed = this::showBar;
        String server = getSharedPreferences("app", MODE_PRIVATE).getString("server", null);
        if (server != null) Offline.send(this, new Api(server, CookieManager.getInstance().getCookie(server)));
        DownloadService.goOn(this);
        again.run();
        showBar();
    }

    @Override protected void onStop() {
        super.onStop();
        OfflineAudio.changed = null;
        Api.MAIN.removeCallbacks(again);
    }

    private void showBar() {
        OfflineAudio a = OfflineAudio.live;
        bar.setVisibility(a == null ? View.GONE : View.VISIBLE);
        if (a == null) return;
        barTitle.setText(a.title());
        barPlay.setImageResource(a.playing() ? R.drawable.ic_pause : R.drawable.ic_play);
        barPlay.setContentDescription(ui.getString(a.playing() ? R.string.pause : R.string.play));
    }

    private int dp(float v) {
        return Math.round(v * getResources().getDisplayMetrics().density);
    }

    private TextView text(String s, int size, int color) {
        TextView t = new TextView(ui);
        t.setText(s);
        t.setTextSize(size);
        t.setTextColor(getColor(color));
        return t;
    }

    private ImageView icon(LinearLayout row, int picture, int words, Runnable does) {
        ImageView v = new ImageView(ui);
        v.setImageResource(picture);
        v.setImageTintList(ColorStateList.valueOf(getColor(R.color.text)));
        v.setScaleType(ImageView.ScaleType.CENTER);
        v.setContentDescription(ui.getString(words));
        android.util.TypedValue press = new android.util.TypedValue();
        ui.getTheme().resolveAttribute(android.R.attr.selectableItemBackgroundBorderless, press, true);
        v.setBackgroundResource(press.resourceId);
        v.setOnClickListener(x -> does.run());
        row.addView(v, new LinearLayout.LayoutParams(dp(44), dp(48)));
        return v;
    }

    private TextView chip(LinearLayout row, String s, boolean main, Runnable does) {
        TextView t = text(s, 13, main ? R.color.accent_fg : R.color.text);
        t.setGravity(Gravity.CENTER);
        t.setMinWidth(dp(48));
        t.setMinHeight(dp(40));
        t.setPadding(dp(14), 0, dp(14), 0);
        t.setBackgroundResource(main ? R.drawable.pill_accent : R.drawable.pill);
        t.setOnClickListener(v -> does.run());
        LinearLayout.LayoutParams p = new LinearLayout.LayoutParams(-2, -2);
        p.setMargins(0, dp(6), dp(8), 0);
        row.addView(t, p);
        return t;
    }

    private String shown = "";

    /** All there is playable, also when asking for a newer version failed. */
    private static boolean done(JSONObject w, long here) {
        String state = w.optString("state");
        return Offline.DONE.equals(state) || (w.optLong("size") > 0 && !Offline.QUEUED.equals(state) && here >= w.optLong("size"));
    }

    private String title(JSONObject w) {
        return w.optBoolean("hidden") ? ui.getString(R.string.hidden_title) : w.optString("title");
    }

    private void fill() {
        List<JSONObject> works = Offline.all(this);
        StringBuilder now = new StringBuilder("" + DownloadService.wifiOnly(this));
        for (JSONObject w : works) {
            File cover = new File(Offline.dir(this, w.optString("path")), "cover");
            now.append('|').append(w.optString("path")).append(w.optString("state")).append(w.optString("error")).append(title(w))
                .append(w.optLong("size")).append(done(w, Offline.here(this, w))).append(cover.lastModified());
        }
        if (now.toString().equals(shown)) { // only the progress moves
            for (JSONObject w : works) progress(w);
            return;
        }
        shown = now.toString();
        amounts.clear();
        bars.clear();
        list.removeAllViews();
        TextView head = text(ui.getString(R.string.on_phone), 22, R.color.text);
        head.setTypeface(Typeface.create("sans-serif-medium", Typeface.NORMAL));
        list.addView(head);
        LinearLayout options = new LinearLayout(ui);
        boolean wifi = DownloadService.wifiOnly(this);
        chip(options, ui.getString(R.string.wifi_only) + " · " + ui.getString(wifi ? R.string.on : R.string.off), false, () -> {
            getSharedPreferences("app", MODE_PRIVATE).edit().putBoolean("wifiOnly", !wifi).apply();
            DownloadService.goOn(this); // a waiting download may be allowed now
            fill();
        });
        list.addView(options);
        if (works.isEmpty()) {
            TextView none = text(ui.getString(R.string.nothing_kept), 14, R.color.muted);
            none.setPadding(0, dp(24), 0, 0);
            list.addView(none);
        }
        for (JSONObject w : works) card(w);
    }

    private void progress(JSONObject w) {
        TextView amount = amounts.get(w.optString("path"));
        if (amount == null) return;
        String state = w.optString("state");
        long here = Offline.here(this, w), size = w.optLong("size");
        boolean done = done(w, here);
        String words = done ? Formatter.formatShortFileSize(this, here)
            : ui.getString(Offline.QUEUED.equals(state) ? R.string.dl_queued : Offline.FAILED.equals(state) ? R.string.dl_failed : R.string.dl_paused)
                + " · " + Formatter.formatShortFileSize(this, here) + " / " + (size > 0 ? Formatter.formatShortFileSize(this, size) : "…");
        if (!words.contentEquals(amount.getText())) amount.setText(words);
        ProgressBar bar = bars.get(w.optString("path"));
        if (bar != null) bar.setProgress(size > 0 ? (int) (here * 1000 / size) : 0);
    }

    private void cover(ImageView into, File picture) {
        if (!picture.exists()) return;
        String key = picture.getPath() + picture.lastModified();
        into.setTag(key);
        Bitmap had = covers.get(key);
        if (had != null) {
            into.setImageBitmap(had);
            return;
        }
        int want = dp(72);
        pictures.execute(() -> {
            BitmapFactory.Options o = new BitmapFactory.Options();
            o.inJustDecodeBounds = true;
            BitmapFactory.decodeFile(picture.getPath(), o);
            o.inSampleSize = Rules.sample(o.outWidth, o.outHeight, want);
            o.inJustDecodeBounds = false;
            Bitmap got = BitmapFactory.decodeFile(picture.getPath(), o);
            if (got == null) return;
            Api.MAIN.post(() -> {
                covers.put(key, got);
                if (key.equals(into.getTag())) into.setImageBitmap(got);
            });
        });
    }

    private void card(JSONObject w) {
        String path = w.optString("path"), state = w.optString("state");
        boolean done = done(w, Offline.here(this, w));
        LinearLayout card = new LinearLayout(ui);
        card.setPadding(0, dp(16), 0, 0);
        ImageView cover = new ImageView(ui);
        cover.setScaleType(ImageView.ScaleType.CENTER_CROP);
        cover.setBackgroundColor(getColor(R.color.raised));
        if (!w.optBoolean("hidden")) cover(cover, new File(Offline.dir(this, path), "cover"));
        card.addView(cover, new LinearLayout.LayoutParams(dp(72), dp(72)));
        LinearLayout side = new LinearLayout(ui);
        side.setOrientation(LinearLayout.VERTICAL);
        side.setPadding(dp(12), 0, 0, 0);
        TextView title = text(title(w), 15, R.color.text);
        title.setMaxLines(2);
        side.addView(title);
        TextView amount = text("", 13, R.color.muted);
        side.addView(amount);
        amounts.put(path, amount);
        if (!done) {
            ProgressBar bar = new ProgressBar(ui, null, android.R.attr.progressBarStyleHorizontal);
            bar.setMax(1000);
            bar.setProgressTintList(ColorStateList.valueOf(getColor(R.color.accent)));
            side.addView(bar, new LinearLayout.LayoutParams(-1, dp(6)));
            bars.put(path, bar);
        }
        progress(w);
        if (!w.optString("error").isEmpty()) side.addView(text(w.optString("error"), 13, R.color.muted));
        LinearLayout buttons = new LinearLayout(ui);
        if (done) chip(buttons, ui.getString(R.string.play), true, () -> choose(w));
        else if (Offline.QUEUED.equals(state)) chip(buttons, ui.getString(R.string.pause), false, () -> {
            DownloadService.pause(this, path);
            fill();
        });
        else chip(buttons, ui.getString(R.string.resume), true, () -> {
            DownloadService.keep(this, path);
            fill();
        });
        chip(buttons, ui.getString(R.string.delete), false, () -> new AlertDialog.Builder(this)
            .setMessage(ui.getString(R.string.delete_ask, title(w)))
            .setPositiveButton(ui.getString(R.string.delete), (d, i) -> {
                if (OfflineAudio.live != null) OfflineAudio.stop();
                DownloadService.delete(this, path);
                fill();
            })
            .setNegativeButton(ui.getString(R.string.cancel), null).show());
        side.addView(buttons);
        card.addView(side, new LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1));
        list.addView(card);
    }

    private void choose(JSONObject w) {
        JSONArray files = w.optJSONArray("files");
        if (files == null) return;
        if (files.length() == 1) {
            play(w, 0);
            return;
        }
        String[] names = new String[files.length()];
        boolean hidden = w.optBoolean("hidden"); // file names tell as much as the title
        for (int i = 0; i < names.length; i++) names[i] = hidden ? String.valueOf(i + 1) : files.optJSONObject(i).optString("name");
        new AlertDialog.Builder(this).setTitle(title(w)).setItems(names, (d, i) -> play(w, i)).show();
    }

    /** Files of the same kind play on from the chosen one. */
    private void play(JSONObject w, int chosen) {
        File dir = Offline.dir(this, w.optString("path"));
        JSONArray files = w.optJSONArray("files");
        String kind = files.optJSONObject(chosen).optString("kind");
        boolean video = "video".equals(kind);
        List<JSONObject> items = new ArrayList<>();
        int index = 0;
        try {
            for (int i = 0; i < files.length(); i++) {
                JSONObject f = files.getJSONObject(i);
                File file = new File(dir, f.getString("local"));
                if (!kind.equals(f.optString("kind")) || !file.exists()) continue;
                if (i == chosen) index = items.size();
                JSONArray tracks = new JSONArray(), subs = f.optJSONArray("subs");
                for (int k = 0; subs != null && k < subs.length(); k++) {
                    JSONObject s = subs.getJSONObject(k);
                    File t = new File(dir, s.getString("local"));
                    if (t.exists()) tracks.put(new JSONObject(s.toString()).put("url", t.getPath()));
                }
                boolean hidden = w.optBoolean("hidden");
                items.add(new JSONObject().put("path", f.optString("path")).put("kept", w.optString("path"))
                    .put("title", hidden && video ? title(w) : f.optString("name")).put("work", hidden && video ? "" : w.optString("title"))
                    .put("durationMs", f.optLong("durationMs")).put("positionMs", Offline.place(this, f.optString("path")))
                    .put("file", file.getPath()).put("url", Uri.fromFile(file).toString()).put("key", file.getName()).put("tracks", tracks));
            }
            if (items.isEmpty()) {
                Toast.makeText(this, ui.getString(R.string.dl_broken), Toast.LENGTH_LONG).show();
            } else if (video) {
                OfflineAudio.stop();
                PlayerActivity.open(this, new JSONObject().put("offline", true).put("items", new JSONArray(items)).put("index", index)
                    .put("positionMs", items.get(index).optLong("positionMs")).put("lang", getSharedPreferences("app", MODE_PRIVATE).getString("lang", "en"))
                    .put("subLang", "on"), "", null);
            } else {
                OfflineAudio.play(this, items, index);
                showBar();
            }
        } catch (JSONException ignored) { }
    }
}
