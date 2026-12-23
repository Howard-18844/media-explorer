package com.davidho.mediaexplorer;

import android.app.Activity;
import android.app.AlertDialog;
import android.content.ActivityNotFoundException;
import android.content.Context;
import android.content.Intent;
import android.content.SharedPreferences;
import android.content.res.Configuration;
import android.graphics.Color;
import android.graphics.PixelFormat;
import android.graphics.drawable.GradientDrawable;
import android.net.Uri;
import android.provider.Settings;
import android.view.ContextThemeWrapper;
import android.view.Gravity;
import android.view.MotionEvent;
import android.view.View;
import android.view.ViewConfiguration;
import android.view.WindowManager;
import android.widget.LinearLayout;
import android.widget.TextView;
import java.util.Locale;

/**
 * Floating lyrics: a small window over other apps with the line being said and the next. It is fed
 * by the page and by the app's player, can be moved, sized and locked in place, and only exists
 * after the user turned it on and allowed it. Main thread only.
 */
final class Overlay {
    private Overlay() {}

    private static LinearLayout box, controls;
    private static TextView now, next, lock;
    private static WindowManager.LayoutParams where;
    private static Context app;
    private static String line = "", after = "";
    private static SoundSettings look = new SoundSettings();
    private static boolean pageOn;

    private static SharedPreferences prefs(Context c) {
        return c.getSharedPreferences("app", Context.MODE_PRIVATE);
    }

    static boolean wanted(Context c) {
        return prefs(c).getBoolean("float", false);
    }

    /** Turned on or off by the user; turning it on explains and asks for the permission if missing. */
    static void want(Activity a, boolean on) {
        prefs(a).edit().putBoolean("float", on).putBoolean("floatLocked", false).apply();
        app = a.getApplicationContext();
        if (!on) hide();
        else if (Settings.canDrawOverlays(a)) show();
        else ask(a);
    }

    /** Resources in the one language chosen for the whole app. */
    static Context words(Context c) {
        Configuration config = new Configuration();
        config.setLocale("zh".equals(prefs(c).getString("lang", "en")) ? Locale.TRADITIONAL_CHINESE : Locale.ENGLISH);
        ContextThemeWrapper w = new ContextThemeWrapper(c, R.style.AppTheme);
        w.applyOverrideConfiguration(config);
        return w;
    }

    private static void ask(Activity a) {
        Context ui = words(a);
        new AlertDialog.Builder(a).setTitle(ui.getString(R.string.float_lyrics)).setMessage(ui.getString(R.string.float_why))
            .setPositiveButton(ui.getString(R.string.open_settings), (d, w) -> {
                try {
                    a.startActivity(new Intent(Settings.ACTION_MANAGE_OVERLAY_PERMISSION, Uri.parse("package:" + a.getPackageName())));
                } catch (ActivityNotFoundException ignored) { }
            })
            .setNegativeButton(ui.getString(R.string.cancel), (d, w) -> prefs(a).edit().putBoolean("float", false).apply())
            .show();
    }

    /** What the page says. Only a change of "on" turns the window on or off: closed by hand, it stays closed. */
    static void page(Activity a, boolean on, String text, String following, SoundSettings s) {
        app = a.getApplicationContext();
        boolean was = pageOn;
        pageOn = on;
        if (on) {
            line = text;
            after = following;
            look = s;
        }
        if (on != was) want(a, on);
        else if (on) show();
    }

    /** What the app's player says. */
    static void player(Context c, String text, String following, SoundSettings s) {
        app = c.getApplicationContext();
        line = text;
        after = following;
        look = s;
        show();
    }

    static void hide() {
        if (box != null) app.getSystemService(WindowManager.class).removeView(box);
        box = null;
    }

    private static int dp(float v) {
        return Math.round(v * app.getResources().getDisplayMetrics().density);
    }

    private static void show() {
        if (app == null || !wanted(app) || !Settings.canDrawOverlays(app)) return;
        if (box == null) build();
        float size = prefs(app).getFloat("floatSize", 1);
        now.setText(line.isEmpty() ? "♪" : line);
        now.setTextSize(17 * size);
        now.setTextColor(Color.parseColor(look.subColor));
        next.setText(after);
        next.setTextSize(13 * size);
        GradientDrawable back = new GradientDrawable();
        back.setCornerRadius(dp(14));
        back.setColor(Color.argb((int) Math.round(Math.max(0.4, look.subBack) * 255), 0x26, 0x26, 0x24));
        box.setBackground(back);
    }

    private static TextView text(Context ui) {
        TextView t = new TextView(ui);
        t.setGravity(Gravity.CENTER);
        t.setTextColor(ui.getColor(R.color.muted));
        return t;
    }

    private static void button(Context ui, TextView t, String words, Runnable does) {
        t.setText(words);
        t.setTextSize(13);
        t.setTextColor(Color.WHITE);
        t.setBackgroundResource(R.drawable.pill);
        t.setMinWidth(dp(48));
        t.setMinHeight(dp(40));
        t.setPadding(dp(10), 0, dp(10), 0);
        t.setOnClickListener(v -> does.run());
        LinearLayout.LayoutParams p = new LinearLayout.LayoutParams(-2, -2);
        p.setMargins(dp(3), dp(4), dp(3), 0);
        controls.addView(t, p);
    }

    private static void size(float by) {
        SharedPreferences p = prefs(app);
        p.edit().putFloat("floatSize", Math.max(0.7f, Math.min(2, p.getFloat("floatSize", 1) + by))).apply();
        show();
    }

    @SuppressWarnings("ClickableViewAccessibility")
    private static void build() {
        Context ui = words(app);
        box = new LinearLayout(ui);
        box.setOrientation(LinearLayout.VERTICAL);
        box.setPadding(dp(14), dp(8), dp(14), dp(8));
        now = text(ui);
        next = text(ui);
        controls = new LinearLayout(ui);
        controls.setGravity(Gravity.CENTER);
        controls.setVisibility(View.GONE);
        box.addView(now, -1, -2);
        box.addView(next, -1, -2);
        box.addView(controls, -1, -2);
        lock = new TextView(ui);
        button(ui, new TextView(ui), "A−", () -> size(-0.15f));
        button(ui, new TextView(ui), "A+", () -> size(0.15f));
        button(ui, lock, ui.getString(prefs(app).getBoolean("floatLocked", false) ? R.string.unlock : R.string.lock), () -> {
            boolean on = !prefs(app).getBoolean("floatLocked", false);
            prefs(app).edit().putBoolean("floatLocked", on).apply();
            lock.setText(ui.getString(on ? R.string.unlock : R.string.lock));
            controls.setVisibility(View.GONE);
        });
        button(ui, new TextView(ui), ui.getString(R.string.close), () -> {
            prefs(app).edit().putBoolean("float", false).apply();
            hide();
        });
        where = new WindowManager.LayoutParams(Math.min(dp(360), app.getResources().getDisplayMetrics().widthPixels - dp(16)),
            WindowManager.LayoutParams.WRAP_CONTENT, WindowManager.LayoutParams.TYPE_APPLICATION_OVERLAY,
            WindowManager.LayoutParams.FLAG_NOT_FOCUSABLE, PixelFormat.TRANSLUCENT);
        where.gravity = Gravity.TOP | Gravity.CENTER_HORIZONTAL;
        where.x = prefs(app).getInt("floatX", 0);
        where.y = prefs(app).getInt("floatY", dp(72));
        WindowManager windows = app.getSystemService(WindowManager.class);
        box.setOnTouchListener(new View.OnTouchListener() {
            private float x, y;
            private int x0, y0;
            private boolean moved;

            @Override public boolean onTouch(View v, MotionEvent e) {
                if (e.getActionMasked() == MotionEvent.ACTION_DOWN) {
                    x = e.getRawX();
                    y = e.getRawY();
                    x0 = where.x;
                    y0 = where.y;
                    moved = false;
                } else if (e.getActionMasked() == MotionEvent.ACTION_MOVE && !prefs(app).getBoolean("floatLocked", false) && box != null) {
                    moved |= Math.hypot(e.getRawX() - x, e.getRawY() - y) > ViewConfiguration.get(app).getScaledTouchSlop();
                    if (moved) {
                        where.x = x0 + Math.round(e.getRawX() - x);
                        where.y = Math.max(0, y0 + Math.round(e.getRawY() - y));
                        windows.updateViewLayout(box, where);
                    }
                } else if (e.getActionMasked() == MotionEvent.ACTION_UP) {
                    if (moved) prefs(app).edit().putInt("floatX", where.x).putInt("floatY", where.y).apply();
                    else controls.setVisibility(controls.getVisibility() == View.VISIBLE ? View.GONE : View.VISIBLE);
                }
                return true;
            }
        });
        windows.addView(box, where);
    }
}
