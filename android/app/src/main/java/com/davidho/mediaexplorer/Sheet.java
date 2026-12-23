package com.davidho.mediaexplorer;

import android.content.Context;
import android.content.res.ColorStateList;
import android.graphics.Typeface;
import android.graphics.drawable.GradientDrawable;
import android.util.TypedValue;
import android.view.Gravity;
import android.view.View;
import android.view.ViewGroup;
import android.widget.FrameLayout;
import android.widget.HorizontalScrollView;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.SeekBar;
import android.widget.TextView;

/** A panel over the lower part of the player, in its graphite and gold; a touch outside closes it. */
final class Sheet extends FrameLayout {
    private final Context ui;
    private final LinearLayout body;
    private final Runnable closed;

    Sheet(Context ui, int title, Runnable closed) {
        super(ui);
        this.ui = ui;
        this.closed = closed;
        setBackgroundColor(0x66000000);
        setOnClickListener(v -> close());
        ScrollView scroll = new ScrollView(ui);
        GradientDrawable back = new GradientDrawable();
        back.setColor(ui.getColor(R.color.raised));
        float r = dp(20);
        back.setCornerRadii(new float[]{r, r, r, r, 0, 0, 0, 0});
        scroll.setBackground(back);
        scroll.setClickable(true); // touches on the panel stay here
        body = new LinearLayout(ui);
        body.setOrientation(LinearLayout.VERTICAL);
        body.setPadding(dp(20), dp(12), dp(20), dp(16));
        scroll.addView(body);
        int width = Math.min(dp(560), ui.getResources().getDisplayMetrics().widthPixels);
        LayoutParams p = new LayoutParams(width, ViewGroup.LayoutParams.WRAP_CONTENT, Gravity.BOTTOM | Gravity.CENTER_HORIZONTAL);
        p.topMargin = dp(32);
        addView(scroll, p);
        TextView t = text(ui.getString(title), 18, R.color.text);
        t.setTypeface(Typeface.create("sans-serif-medium", Typeface.NORMAL));
        body.addView(t);
    }

    void close() {
        ViewGroup parent = (ViewGroup) getParent();
        if (parent == null) return;
        parent.removeView(this);
        closed.run();
    }

    /** Takes everything but the title away, to be filled anew. */
    void clear() {
        body.removeViews(1, body.getChildCount() - 1);
    }

    private int dp(float v) {
        return Math.round(TypedValue.applyDimension(TypedValue.COMPLEX_UNIT_DIP, v, ui.getResources().getDisplayMetrics()));
    }

    private TextView text(String s, int size, int color) {
        TextView t = new TextView(ui);
        t.setText(s);
        t.setTextSize(size);
        t.setTextColor(ui.getColor(color));
        return t;
    }

    private void add(View v, int top) {
        LinearLayout.LayoutParams p = new LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        p.topMargin = dp(top);
        body.addView(v, p);
    }

    TextView note(String s) {
        TextView t = text(s, 13, R.color.muted);
        add(t, 10);
        return t;
    }

    private TextView chip(String s, boolean on, Runnable does) {
        TextView t = text(s, 13, on ? R.color.accent_fg : R.color.text);
        t.setGravity(Gravity.CENTER);
        t.setMinWidth(dp(48));
        t.setMinHeight(dp(40));
        t.setPadding(dp(14), 0, dp(14), 0);
        t.setBackgroundResource(on ? R.drawable.pill_accent : R.drawable.pill);
        t.setSelected(on);
        t.setOnClickListener(v -> does.run());
        return t;
    }

    interface Pick {
        void pick(int index);
    }

    /** A row of choices under a name; the chosen one (-1: none) is gold. */
    void chips(String name, String[] names, int chosen, Pick pick) {
        if (name != null) note(name);
        LinearLayout row = new LinearLayout(ui);
        for (int i = 0; i < names.length; i++) {
            int at = i;
            LinearLayout.LayoutParams p = new LinearLayout.LayoutParams(ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT);
            p.rightMargin = dp(6);
            row.addView(chip(names[i], i == chosen, () -> pick.pick(at)), p);
        }
        HorizontalScrollView h = new HorizontalScrollView(ui);
        h.setHorizontalScrollBarEnabled(false);
        h.addView(row);
        add(h, 6);
    }

    void toggle(String name, boolean on, Runnable does) {
        chips(null, new String[]{name + " · " + ui.getString(on ? R.string.on : R.string.off)}, on ? 0 : -1, i -> does.run());
    }

    interface Words {
        String of(int value);
    }

    interface Moved {
        void to(int value, boolean done);
    }

    void slider(String name, int min, int max, int value, Words words, Moved moved) {
        TextView t = note(name + " · " + words.of(value));
        SeekBar bar = new SeekBar(ui);
        bar.setMax(max - min);
        bar.setProgress(value - min);
        ColorStateList gold = ColorStateList.valueOf(ui.getColor(R.color.accent));
        bar.setProgressTintList(gold);
        bar.setThumbTintList(gold);
        bar.setMinimumHeight(dp(40));
        bar.setContentDescription(name);
        bar.setOnSeekBarChangeListener(new SeekBar.OnSeekBarChangeListener() {
            @Override public void onProgressChanged(SeekBar b, int p, boolean user) {
                if (!user) return;
                t.setText(name + " · " + words.of(p + min));
                moved.to(p + min, false);
            }

            @Override public void onStartTrackingTouch(SeekBar b) { }

            @Override public void onStopTrackingTouch(SeekBar b) {
                moved.to(b.getProgress() + min, true);
            }
        });
        add(bar, 0);
    }
}
