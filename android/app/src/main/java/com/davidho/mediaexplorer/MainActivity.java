package com.davidho.mediaexplorer;

import android.Manifest;
import android.app.Activity;
import android.app.AlertDialog;
import android.app.DownloadManager;
import android.content.ActivityNotFoundException;
import android.content.ClipData;
import android.content.Context;
import android.content.Intent;
import android.content.SharedPreferences;
import android.content.pm.ActivityInfo;
import android.content.pm.PackageManager;
import android.graphics.Bitmap;
import android.graphics.Rect;
import android.graphics.BitmapFactory;
import android.graphics.Insets;
import android.media.AudioManager;
import android.net.Uri;
import android.os.Build;
import android.os.Bundle;
import android.os.Environment;
import android.os.Parcelable;
import android.provider.Settings;
import android.text.InputType;
import android.view.Gravity;
import android.view.KeyEvent;
import android.view.View;
import android.view.ViewGroup;
import android.view.WindowInsets;
import android.view.WindowInsetsController;
import android.view.WindowManager;
import android.webkit.CookieManager;
import android.webkit.JavascriptInterface;
import android.webkit.RenderProcessGoneDetail;
import android.webkit.URLUtil;
import android.webkit.ValueCallback;
import android.webkit.WebChromeClient;
import android.webkit.WebResourceError;
import android.webkit.WebResourceRequest;
import android.webkit.WebResourceResponse;
import android.webkit.WebSettings;
import android.webkit.WebView;
import android.webkit.WebViewClient;
import android.widget.Button;
import android.widget.EditText;
import android.widget.FrameLayout;
import android.widget.LinearLayout;
import android.widget.TextView;
import android.widget.Toast;
import java.io.InputStream;
import java.net.HttpURLConnection;
import java.net.URL;
import java.util.ArrayList;
import java.util.List;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

/**
 * Shows the server's web page and gives it what a page can't have: MX Player, the phone's volume and
 * brightness, and playing with the screen off.
 */
public class MainActivity extends Activity {
    private static final int REQ_MX = 1, REQ_NOTIFY = 2, REQ_STORAGE = 3, REQ_FILE = 4;
    private static final String MX_PRO = "com.mxtech.videoplayer.pro", MX_FREE = "com.mxtech.videoplayer.ad";

    private SharedPreferences prefs;
    private String server;
    private FrameLayout root;
    private WebView web;
    private View custom; // the page's own fullscreen view
    private boolean filled; // the page shows a video over the whole screen without that view
    private WebChromeClient.CustomViewCallback customDone;
    private final ExecutorService io = Executors.newSingleThreadExecutor();
    private String artUrl = "";
    private Bitmap art;
    private volatile float brightness = -1; // -1: follows the phone
    private boolean askedNotify;
    private ValueCallback<Uri[]> chooser; // a file field of the page that waits for its file
    private String link; // a place in the page that was asked for (the widget), until it is shown

    private PlaybackService.Buttons buttons; // the page's own, for the notification

    @Override protected void onCreate(Bundle saved) {
        super.onCreate(saved);
        prefs = getSharedPreferences("app", MODE_PRIVATE);
        root = new FrameLayout(this);
        root.setBackgroundColor(getColor(R.color.bg));
        setContentView(root);
        navColour = getWindow().getNavigationBarColor();
        // The phone's buttons lie over a video that fills the screen; it does not move for them.
        if (Build.VERSION.SDK_INT >= 30) getWindow().setDecorFitsSystemWindows(false);
        root.setOnApplyWindowInsetsListener((v, in) -> {
            room = in;
            // Android 15 draws apps under the bars; the page keeps clear of them except in fullscreen.
            if (custom != null || filled) v.setPadding(0, 0, 0, 0);
            else if (Build.VERSION.SDK_INT >= 30) {
                Insets i = in.getInsets(WindowInsets.Type.systemBars() | WindowInsets.Type.displayCutout() | WindowInsets.Type.ime());
                v.setPadding(i.left, i.top, i.right, i.bottom);
                // Not CONSUMED: that would not reach the page, which would keep the margins it had when turned sideways.
                return new WindowInsets.Builder().build();
            }
            return in;
        });
        buttons = (action, pos) -> {
            try {
                JSONObject e = new JSONObject().put("type", "media").put("action", action);
                if (pos >= 0) e.put("positionMs", pos);
                runOnUiThread(() -> post(e));
            } catch (JSONException ignored) { }
        };
        if (PlayerActivity.live != null) PlayerActivity.live.pageButtons = buttons;
        else if (OfflineAudio.live != null) OfflineAudio.live.pageButtons = buttons;
        else PlaybackService.buttons = buttons;
        Events.listener = () -> runOnUiThread(() -> {
            if (web != null) web.evaluateJavascript("window.dispatchEvent(new Event('me-native'))", null);
        });
        server = prefs.getString("server", null);
        // Once: not again when Android rebuilds the window or brings it back from the recent apps.
        if (saved == null && (getIntent().getFlags() & Intent.FLAG_ACTIVITY_LAUNCHED_FROM_HISTORY) == 0) link = linkOf(getIntent());
        if (server == null) askServer();
        else openServer();
    }

    private static String linkOf(Intent i) {
        String s = i.getStringExtra(ResumeWidget.LINK);
        return WidgetData.isLink(s) ? s : null;
    }

    @Override protected void onNewIntent(Intent intent) {
        super.onNewIntent(intent);
        String to = linkOf(intent);
        if (to == null) return;
        if (web != null && shown && sorry == null && Server.owns(server, web.getUrl())) {
            // Within the page, so what plays goes on.
            web.evaluateJavascript("location.hash=" + JSONObject.quote(to), null);
        } else {
            link = to;
            if (server != null) openServer();
        }
    }

    // ---- the page ----

    private boolean shown; // the server's page has come
    private View sorry; // "can't reach the server", in its place

    private void openServer() {
        // Nothing of the page before may linger: its fullscreen view, the turned screen, what it played.
        Overlay.hide();
        custom = null;
        customDone = null;
        filled = false;
        brightness = -1;
        light(WindowManager.LayoutParams.BRIGHTNESS_OVERRIDE_NONE);
        setRequestedOrientation(ActivityInfo.SCREEN_ORIENTATION_UNSPECIFIED);
        getWindow().clearFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON);
        bars(true);
        if (PlayerActivity.live == null && OfflineAudio.live == null) PlaybackService.update(this, null);
        root.removeAllViews();
        sorry = null;
        if (web != null) web.destroy();
        web = new WebView(this);
        web.setBackgroundColor(getColor(R.color.bg));
        WebSettings s = web.getSettings();
        s.setJavaScriptEnabled(true);
        s.setDomStorageEnabled(true);
        s.setMediaPlaybackRequiresUserGesture(false);
        s.setAllowFileAccess(false);
        s.setAllowContentAccess(false);
        web.addJavascriptInterface(new Bridge(), "MEApp");
        WebView page = web;
        shown = false;
        // Away from home nothing refuses the call, so Android waits for minutes. Offer what is kept
        // here after a few seconds; the page still comes when the server answers after all.
        page.postDelayed(() -> { if (page == web && !shown) unreachable(); }, 7000);
        web.setWebViewClient(new WebViewClient() {
            @Override public void onPageCommitVisible(WebView v, String url) {
                if (v != web || !Server.owns(server, url)) return;
                shown = true;
                link = null;
                if (sorry != null) root.removeView(sorry);
                sorry = null;
                v.setVisibility(View.VISIBLE);
            }

            @Override public void onPageFinished(WebView v, String url) {
                // The server answers again: it hears what was played without it.
                if (Server.owns(server, url)) Offline.send(MainActivity.this, new Api(server, CookieManager.getInstance().getCookie(server)));
            }

            @Override public boolean shouldOverrideUrlLoading(WebView v, WebResourceRequest r) {
                // Links to other sites open in the browser, away from the bridge.
                String url = r.getUrl().toString();
                if (Server.owns(server, url)) return false;
                String moved = r.isForMainFrame() && r.isRedirect() ? Server.movedTo(server, url) : null;
                if (moved != null) {
                    server = moved;
                    prefs.edit().putString("server", moved).apply();
                    return false;
                }
                try {
                    startActivity(new Intent(Intent.ACTION_VIEW, r.getUrl()));
                } catch (ActivityNotFoundException ignored) { }
                return true;
            }

            @Override public void onReceivedError(WebView v, WebResourceRequest r, WebResourceError e) {
                if (r.isForMainFrame()) unreachable();
            }

            @Override public void onReceivedHttpError(WebView v, WebResourceRequest r, WebResourceResponse e) {
                // Something else answers there, or a proxy in front of a server that is down.
                if (r.isForMainFrame() && (e.getStatusCode() == 404 || e.getStatusCode() >= 500)) unreachable();
            }

            @Override public boolean onRenderProcessGone(WebView v, RenderProcessGoneDetail d) {
                openServer(); // Android took the page's process for its memory: load it again
                return true;
            }
        });
        web.setWebChromeClient(new WebChromeClient() {
            @Override public boolean onShowFileChooser(WebView v, ValueCallback<Uri[]> done, FileChooserParams params) {
                return chooseFile(done, params);
            }

            @Override public void onShowCustomView(View v, CustomViewCallback done) {
                if (custom != null) {
                    done.onCustomViewHidden();
                    return;
                }
                custom = v;
                customDone = done;
                root.addView(v, full());
                web.setVisibility(View.INVISIBLE);
                bars(false);
            }

            @Override public void onHideCustomView() {
                if (custom == null) return;
                root.removeView(custom);
                custom = null;
                web.setVisibility(View.VISIBLE);
                bars(true);
                setRequestedOrientation(ActivityInfo.SCREEN_ORIENTATION_UNSPECIFIED);
                customDone.onCustomViewHidden();
            }
        });
        web.setDownloadListener((url, agent, disposition, mime, length) -> download(url, disposition, mime));
        root.addView(web, full());
        web.loadUrl(link == null ? server : server + "/" + link);
    }

    private boolean chooseFile(ValueCallback<Uri[]> done, WebChromeClient.FileChooserParams params) {
        if (chooser != null) chooser.onReceiveValue(null);
        chooser = done;
        Intent i = new Intent(Intent.ACTION_GET_CONTENT).addCategory(Intent.CATEGORY_OPENABLE).setType("*/*");
        String[] types = Rules.mimeTypes(params.getAcceptTypes());
        if (types.length == 1) i.setType(types[0]);
        else if (types.length > 1) i.putExtra(Intent.EXTRA_MIME_TYPES, types);
        i.putExtra(Intent.EXTRA_ALLOW_MULTIPLE, params.getMode() == WebChromeClient.FileChooserParams.MODE_OPEN_MULTIPLE);
        try {
            startActivityForResult(i, REQ_FILE);
        } catch (ActivityNotFoundException e) {
            chooser = null;
            done.onReceiveValue(null);
        }
        return true;
    }

    /** The page's field must hear something, also "nothing", or it won't open again. */
    private void chosen(int code, Intent data) {
        if (chooser == null) return;
        List<Uri> files = new ArrayList<>();
        if (code == RESULT_OK && data != null) {
            ClipData many = data.getClipData();
            if (many != null) for (int i = 0; i < many.getItemCount(); i++) files.add(many.getItemAt(i).getUri());
            else if (data.getData() != null) files.add(data.getData());
        }
        chooser.onReceiveValue(files.isEmpty() ? null : files.toArray(new Uri[0]));
        chooser = null;
    }

    private static ViewGroup.LayoutParams full() {
        return new FrameLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.MATCH_PARENT);
    }

    private void download(String url, String disposition, String mime) {
        if (!Server.owns(server, url)) return;
        // "Open in another app": a link that needs no sign-in. Only when no app takes it, it is downloaded.
        if (Uri.parse(url).getEncodedPath().startsWith("/api/open/")) {
            try {
                startActivity(new Intent(Intent.ACTION_VIEW).setDataAndType(Uri.parse(url), mime));
                return;
            } catch (ActivityNotFoundException ignored) { }
        }
        if (Build.VERSION.SDK_INT < 29 && checkSelfPermission(Manifest.permission.WRITE_EXTERNAL_STORAGE) != PackageManager.PERMISSION_GRANTED) {
            Toast.makeText(this, R.string.download_allow, Toast.LENGTH_LONG).show();
            requestPermissions(new String[]{Manifest.permission.WRITE_EXTERNAL_STORAGE}, REQ_STORAGE);
            return;
        }
        DownloadManager.Request r = new DownloadManager.Request(Uri.parse(url));
        String cookie = CookieManager.getInstance().getCookie(url);
        if (cookie != null) r.addRequestHeader("Cookie", cookie);
        r.setNotificationVisibility(DownloadManager.Request.VISIBILITY_VISIBLE_NOTIFY_COMPLETED);
        try {
            r.setDestinationInExternalPublicDir(Environment.DIRECTORY_DOWNLOADS, URLUtil.guessFileName(url, disposition, mime));
            getSystemService(DownloadManager.class).enqueue(r);
        } catch (RuntimeException e) { // no storage, or downloads turned off on this phone
            Toast.makeText(this, R.string.download_failed, Toast.LENGTH_LONG).show();
        }
    }

    private volatile WindowInsets room; // the last there were
    private boolean controlsShown; // the page's, over a video that fills the screen
    private int navColour;

    @SuppressWarnings("deprecation")
    private void phoneButtons(boolean show) {
        if (Build.VERSION.SDK_INT >= 30) {
            WindowInsetsController c = getWindow().getInsetsController();
            if (c == null) return;
            if (show) c.show(WindowInsets.Type.navigationBars());
            else c.hide(WindowInsets.Type.navigationBars());
        } else {
            getWindow().getDecorView().setSystemUiVisibility(View.SYSTEM_UI_FLAG_FULLSCREEN | View.SYSTEM_UI_FLAG_LAYOUT_STABLE
                | View.SYSTEM_UI_FLAG_LAYOUT_FULLSCREEN | View.SYSTEM_UI_FLAG_LAYOUT_HIDE_NAVIGATION
                | (show ? 0 : View.SYSTEM_UI_FLAG_IMMERSIVE_STICKY | View.SYSTEM_UI_FLAG_HIDE_NAVIGATION));
        }
    }

    @SuppressWarnings("deprecation")
    private void bars(boolean show) {
        getWindow().setNavigationBarColor(show ? navColour : 0x80000000);
        if (Build.VERSION.SDK_INT >= 30) {
            WindowInsetsController c = getWindow().getInsetsController();
            if (c != null) {
                c.setSystemBarsBehavior(WindowInsetsController.BEHAVIOR_SHOW_TRANSIENT_BARS_BY_SWIPE);
                if (show) c.show(WindowInsets.Type.systemBars());
                else c.hide(WindowInsets.Type.systemBars());
            }
        } else {
            getWindow().getDecorView().setSystemUiVisibility(show ? 0 : View.SYSTEM_UI_FLAG_IMMERSIVE_STICKY | View.SYSTEM_UI_FLAG_FULLSCREEN
                | View.SYSTEM_UI_FLAG_HIDE_NAVIGATION | View.SYSTEM_UI_FLAG_LAYOUT_STABLE | View.SYSTEM_UI_FLAG_LAYOUT_FULLSCREEN
                | View.SYSTEM_UI_FLAG_LAYOUT_HIDE_NAVIGATION);
        }
        if (Build.VERSION.SDK_INT >= 28) {
            WindowManager.LayoutParams p = getWindow().getAttributes();
            p.layoutInDisplayCutoutMode = show ? WindowManager.LayoutParams.LAYOUT_IN_DISPLAY_CUTOUT_MODE_DEFAULT
                : WindowManager.LayoutParams.LAYOUT_IN_DISPLAY_CUTOUT_MODE_SHORT_EDGES;
            getWindow().setAttributes(p);
        }
        root.requestApplyInsets();
    }

    @Override public boolean dispatchKeyEvent(KeyEvent e) {
        // The web view would leave fullscreen by itself, even with the screen locked.
        if (e.getKeyCode() == KeyEvent.KEYCODE_BACK && custom != null) {
            if (e.getAction() == KeyEvent.ACTION_UP && !e.isCanceled()) onBackPressed();
            return true;
        }
        return super.dispatchKeyEvent(e);
    }

    @SuppressWarnings("deprecation")
    @Override public void onBackPressed() {
        // The page handles its own steps back (leave fullscreen, close the player, up a folder).
        if (web == null || web.getVisibility() == View.GONE) { // INVISIBLE is fullscreen
            moveTaskToBack(true);
            return;
        }
        WebView asked = web;
        asked.evaluateJavascript("!!(window.meBack && window.meBack())", done -> {
            if ("true".equals(done) || asked != web) return;
            if (asked.canGoBack()) asked.goBack();
            else moveTaskToBack(true);
        });
    }

    // ---- the server's address ----

    private void askServer() {
        EditText in = new EditText(this);
        in.setHint(R.string.server_hint);
        in.setInputType(InputType.TYPE_CLASS_TEXT | InputType.TYPE_TEXT_VARIATION_URI);
        in.setSingleLine();
        if (server != null) in.setText(server);
        FrameLayout box = new FrameLayout(this);
        int pad = (int) (20 * getResources().getDisplayMetrics().density);
        box.setPadding(pad, 0, pad, 0);
        box.addView(in);
        AlertDialog.Builder b = new AlertDialog.Builder(this).setTitle(R.string.server_title).setMessage(R.string.server_help)
            .setView(box).setCancelable(server != null).setPositiveButton(R.string.connect, null);
        if (server != null) b.setNegativeButton(R.string.cancel, null);
        AlertDialog d = b.create();
        d.setOnShowListener(x -> d.getButton(AlertDialog.BUTTON_POSITIVE).setOnClickListener(v -> {
            String s = Server.normalize(in.getText().toString());
            if (s == null) {
                in.setError(getString(R.string.server_bad));
                return;
            }
            server = s;
            prefs.edit().putString("server", s).apply();
            d.dismiss();
            openServer();
        }));
        d.show();
    }

    private void unreachable() {
        if (web != null) web.setVisibility(View.GONE);
        if (sorry != null) root.removeView(sorry);
        LinearLayout box = new LinearLayout(this);
        sorry = box;
        box.setOrientation(LinearLayout.VERTICAL);
        box.setGravity(Gravity.CENTER);
        TextView t = new TextView(this);
        t.setText(getString(R.string.unreachable, server));
        t.setTextSize(17);
        t.setGravity(Gravity.CENTER);
        t.setTextColor(getColor(R.color.text));
        t.setPadding(40, 0, 40, 60);
        Button retry = new Button(this), change = new Button(this);
        retry.setBackgroundResource(R.drawable.pill_accent);
        retry.setTextColor(getColor(R.color.accent_fg));
        change.setBackgroundResource(R.drawable.pill);
        int side = (int) (28 * getResources().getDisplayMetrics().density);
        for (Button b : new Button[]{retry, change}) {
            b.setAllCaps(false);
            b.setStateListAnimator(null);
            b.setPadding(side, 0, side, 0);
        }
        retry.setText(R.string.retry);
        retry.setOnClickListener(v -> openServer());
        change.setText(R.string.change_server);
        change.setOnClickListener(v -> askServer());
        LinearLayout.LayoutParams p = new LinearLayout.LayoutParams(ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        box.addView(t);
        p.setMargins(0, 0, 0, side / 2);
        box.addView(retry, p);
        box.addView(change, p);
        Button kept = new Button(this);
        kept.setBackgroundResource(R.drawable.pill);
        kept.setAllCaps(false);
        kept.setStateListAnimator(null);
        kept.setPadding(side, 0, side, 0);
        kept.setText(R.string.on_phone);
        kept.setOnClickListener(v -> startActivity(new Intent(this, OfflineActivity.class)));
        p = new LinearLayout.LayoutParams(p);
        p.topMargin = side / 2;
        box.addView(kept, p);
        root.addView(box, full());
    }

    // ---- events for the page ----

    /** Queues an event; the page takes it now, or when it has loaded again. */
    private void post(JSONObject e) {
        Events.post(this, e);
    }

    // ---- MX Player ----

    private String mx() {
        for (String p : new String[]{MX_PRO, MX_FREE}) {
            try {
                getPackageManager().getPackageInfo(p, 0);
                return p;
            } catch (PackageManager.NameNotFoundException ignored) { }
        }
        return null;
    }

    private void startMx(JSONObject r) throws JSONException {
        String pkg = mx();
        if (pkg == null) {
            mxError(r.optString("path"), R.string.mx_missing);
            return;
        }
        Uri uri = Uri.parse(server + r.getString("url"));
        Intent i = new Intent(Intent.ACTION_VIEW);
        // MX only gives a result for a web address when its screen is named outright.
        i.setClassName(pkg, pkg.equals(MX_PRO) ? "com.mxtech.videoplayer.ActivityScreen" : "com.mxtech.videoplayer.ad.ActivityScreen");
        i.setDataAndType(uri, "audio".equals(r.optString("kind")) ? "audio/*" : "video/*");
        i.putExtra("title", r.optString("title"));
        i.putExtra("position", Math.max(1, r.optInt("positionMs"))); // given, so MX neither asks nor uses its own memory
        i.putExtra("return_result", true);
        i.putExtra("video_list", new Parcelable[]{uri}); // just this one: a result only names the last file
        i.putExtra("video_list_is_explicit", true);
        JSONArray subs = r.optJSONArray("subs");
        if (subs != null && subs.length() > 0) {
            List<Uri> uris = new ArrayList<>(), on = new ArrayList<>();
            List<String> names = new ArrayList<>();
            for (int k = 0; k < subs.length(); k++) {
                JSONObject t = subs.getJSONObject(k);
                Uri u = Uri.parse(server + t.getString("url"));
                uris.add(u);
                names.add(t.optString("name"));
                if (t.optBoolean("on")) on.add(u);
            }
            i.putExtra("subs", uris.toArray(new Parcelable[0]));
            i.putExtra("subs.name", names.toArray(new String[0]));
            i.putExtra("subs.enable", on.toArray(new Parcelable[0]));
        }
        // Kept outside the activity, which Android may throw away while MX is open.
        prefs.edit().putString("mxPath", r.getString("path")).putInt("mxDuration", r.optInt("durationMs")).commit();
        try {
            startActivityForResult(i, REQ_MX);
        } catch (ActivityNotFoundException | SecurityException e) {
            mxError(r.getString("path"), R.string.mx_missing);
        }
    }

    private void mxError(String path, int text) {
        try {
            post(new JSONObject().put("type", "mx").put("path", path).put("positionMs", 0).put("durationMs", 0)
                .put("finished", false).put("error", getString(text)));
        } catch (JSONException ignored) { }
    }

    @Override protected void onActivityResult(int req, int code, Intent data) {
        super.onActivityResult(req, code, data);
        if (req == REQ_FILE) chosen(code, data);
        if (req != REQ_MX) return;
        String path = prefs.getString("mxPath", null);
        if (path == null) return;
        int known = prefs.getInt("mxDuration", 0);
        prefs.edit().remove("mxPath").remove("mxDuration").apply();
        int pos = data == null ? -1 : data.getIntExtra("position", -1);
        String endBy = data == null ? null : data.getStringExtra("end_by");
        MxResult r = new MxResult(code, endBy, pos, data == null ? 0 : data.getIntExtra("duration", 0), known);
        if (r.failed) {
            mxError(path, R.string.mx_failed);
            return;
        }
        try {
            // Closed without a word about the place: zeros, and the page leaves what is saved alone.
            boolean told = data != null && r.hasPlace(code, pos);
            post(new JSONObject().put("type", "mx").put("path", path).put("positionMs", told ? r.positionMs : 0)
                .put("durationMs", told ? r.durationMs : 0).put("finished", told && r.finished));
        } catch (JSONException ignored) { }
    }

    // ---- what the page can call (on a thread of the web view, not the main one) ----

    private final class Bridge {
        @JavascriptInterface public String version() {
            try {
                return getPackageManager().getPackageInfo(getPackageName(), 0).versionName;
            } catch (PackageManager.NameNotFoundException e) {
                return "";
            }
        }

        /** Floating lyrics: {on, line, next, look} with look as the page's subtitle settings. */
        @JavascriptInterface public void floatLyrics(String json) {
            runOnUiThread(() -> {
                if (isDestroyed() || PlayerActivity.live != null) return;
                try {
                    JSONObject o = new JSONObject(json);
                    Overlay.page(MainActivity.this, o.optBoolean("on"), o.optString("line"), o.optString("next"),
                        SoundSettings.of(new JSONObject().put("subs", o.optJSONObject("look"))));
                } catch (JSONException ignored) { }
            });
        }

        /** Keeps a work (folder or file) on the phone. */
        @JavascriptInterface public void keepOffline(String path) {
            runOnUiThread(() -> {
                if (isDestroyed() || path == null || path.isEmpty()) return;
                if (Build.VERSION.SDK_INT >= 33 && !askedNotify) {
                    askedNotify = true;
                    requestPermissions(new String[]{Manifest.permission.POST_NOTIFICATIONS}, REQ_NOTIFY);
                }
                DownloadService.keep(MainActivity.this, path);
            });
        }

        /** What is kept or on its way: [{path, state, done, total}]. */
        @JavascriptInterface public String offlineState() {
            JSONArray out = new JSONArray();
            for (JSONObject w : Offline.all(MainActivity.this)) {
                try {
                    out.put(new JSONObject().put("path", w.optString("path")).put("state", w.optString("state"))
                        .put("done", Offline.here(MainActivity.this, w)).put("total", w.optLong("size")));
                } catch (JSONException ignored) { }
            }
            return out.toString();
        }

        /** The kept paths (a JSON list) to show as hidden. */
        @JavascriptInterface public void hideKept(String json) {
            runOnUiThread(() -> {
                try {
                    JSONArray list = new JSONArray(json);
                    java.util.Set<String> paths = new java.util.HashSet<>();
                    for (int i = 0; i < list.length(); i++) paths.add(list.getString(i));
                    Offline.hide(MainActivity.this, paths);
                    if (OfflineAudio.live != null) OfflineAudio.live.tell();
                } catch (JSONException ignored) { }
            });
        }

        @JavascriptInterface public void openOffline() {
            runOnUiThread(() -> startActivity(new Intent(MainActivity.this, OfflineActivity.class)));
        }

        /** File fields of the page work (from app 1.3.0). */
        @JavascriptInterface public boolean picksFiles() {
            return true;
        }

        @JavascriptInterface public boolean hasMx() {
            return mx() != null;
        }

        @JavascriptInterface public void openMx(String json) {
            runOnUiThread(() -> {
                try {
                    startMx(new JSONObject(json));
                } catch (JSONException ignored) { }
            });
        }

        @JavascriptInterface public String takeEvents() {
            return Events.take(MainActivity.this);
        }

        /** Plays a queue of videos in this app's own player; false when the request can't be read. */
        @JavascriptInterface public boolean openVideo(String json) {
            try {
                JSONObject r = new JSONObject(json);
                String cookie = CookieManager.getInstance().getCookie(server);
                runOnUiThread(() -> {
                    if (!isDestroyed() && PlayerActivity.live == null) PlayerActivity.open(MainActivity.this, r, server, cookie);
                });
                return true;
            } catch (JSONException e) {
                return false;
            }
        }

        /** Subtitle files of a video that waits in the player's queue. */
        @JavascriptInterface public void videoSubs(String path, String json) {
            runOnUiThread(() -> {
                if (PlayerActivity.live != null) PlayerActivity.live.addSubs(path, json);
                else PlayerActivity.addSubsToRequest(path, json);
            });
        }

        private AudioManager audio() {
            return getSystemService(AudioManager.class);
        }

        @JavascriptInterface public float getVolume() {
            AudioManager a = audio();
            return a.getStreamVolume(AudioManager.STREAM_MUSIC) / (float) Math.max(1, a.getStreamMaxVolume(AudioManager.STREAM_MUSIC));
        }

        @JavascriptInterface public void setVolume(float v) {
            AudioManager a = audio();
            try {
                a.setStreamVolume(AudioManager.STREAM_MUSIC, Math.round(clamp(v) * a.getStreamMaxVolume(AudioManager.STREAM_MUSIC)), 0);
            } catch (SecurityException ignored) { } // Do Not Disturb
        }

        @JavascriptInterface public float getBrightness() {
            if (brightness >= 0) return brightness;
            return clamp(Settings.System.getInt(getContentResolver(), Settings.System.SCREEN_BRIGHTNESS, 128) / 255f);
        }

        /** Only this app's window, and only while it is open; the phone's own setting stays. */
        @JavascriptInterface public void setBrightness(float v) {
            brightness = clamp(v);
            runOnUiThread(() -> light(Math.max(0.01f, brightness)));
        }

        @JavascriptInterface public void fullscreen(boolean on, boolean landscape) {
            runOnUiThread(() -> {
                // While a video fills the screen only the page's button turns it, not the phone.
                setRequestedOrientation(!on ? ActivityInfo.SCREEN_ORIENTATION_UNSPECIFIED
                    : landscape ? ActivityInfo.SCREEN_ORIENTATION_SENSOR_LANDSCAPE : ActivityInfo.SCREEN_ORIENTATION_PORTRAIT);
                filled = on;
                bars(!on);
                if (on && controlsShown) phoneButtons(true);
                if (!on) {
                    brightness = -1;
                    light(WindowManager.LayoutParams.BRIGHTNESS_OVERRIDE_NONE);
                }
            });
        }

        /** While a video fills the screen the phone's own buttons come and go with the page's controls. */
        @JavascriptInterface public void controls(boolean shown) {
            runOnUiThread(() -> {
                controlsShown = shown; // may come before fullscreen() does
                if (filled) phoneButtons(shown);
            });
        }

        /** The room they take, in the page's pixels, also while they are hidden. */
        @JavascriptInterface public String buttonRoom() {
            WindowInsets in = room;
            if (in == null) return "{}";
            Rect r = PlayerActivity.phoneButtons(in);
            float d = getResources().getDisplayMetrics().density;
            try {
                return new JSONObject().put("left", r.left / d).put("right", r.right / d).put("bottom", r.bottom / d).toString();
            } catch (JSONException e) {
                return "{}";
            }
        }

        @JavascriptInterface public void changeServer() {
            runOnUiThread(MainActivity.this::askServer);
        }

        @JavascriptInterface public void nowPlaying(String json) {
            runOnUiThread(() -> showPlaying(json));
        }
    }

    private void light(float v) {
        WindowManager.LayoutParams p = getWindow().getAttributes();
        p.screenBrightness = v;
        getWindow().setAttributes(p);
    }

    private static float clamp(float v) {
        return Math.max(0, Math.min(1, v));
    }

    private void showPlaying(String json) {
        if (isDestroyed() || PlayerActivity.live != null) return; // that player speaks for itself
        PlaybackService.Now n = null;
        boolean video = false;
        try {
            if (!"null".equals(json)) {
                JSONObject o = new JSONObject(json);
                n = new PlaybackService.Now();
                n.title = o.optString("title");
                n.artist = o.optString("artist");
                n.playing = o.optBoolean("playing");
                n.positionMs = o.optLong("positionMs");
                n.durationMs = o.optLong("durationMs");
                n.rate = (float) o.optDouble("rate", 1);
                video = o.optBoolean("video");
                loadArt(o.optString("art"));
                n.art = art;
            }
        } catch (JSONException e) {
            return;
        }
        if (OfflineAudio.live != null) { // what is played from the phone keeps the notification until the page plays
            if (n == null || !n.playing) return;
            OfflineAudio.stop();
        }
        if (n != null && n.playing && video) getWindow().addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON);
        else getWindow().clearFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON);
        // Paused before anything played: nothing to show yet.
        if (n != null && !n.playing && PlaybackService.now == null) return;
        if (n != null && n.playing && !askedNotify && Build.VERSION.SDK_INT >= 33
            && checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED) {
            askedNotify = true;
            requestPermissions(new String[]{Manifest.permission.POST_NOTIFICATIONS}, REQ_NOTIFY);
        }
        PlaybackService.update(this, n);
    }

    private void loadArt(String path) {
        if (path.equals(artUrl)) return;
        artUrl = path;
        art = PlaybackService.art = null;
        if (!path.startsWith("/")) return;
        String url = server + path, cookie = CookieManager.getInstance().getCookie(server);
        io.execute(() -> {
            Bitmap b = null;
            try {
                HttpURLConnection c = (HttpURLConnection) new URL(url).openConnection();
                c.setConnectTimeout(8000);
                c.setReadTimeout(8000);
                c.setInstanceFollowRedirects(false);
                if (cookie != null) c.setRequestProperty("Cookie", cookie);
                if (c.getResponseCode() == 200) {
                    try (InputStream in = c.getInputStream()) {
                        b = BitmapFactory.decodeStream(in);
                    }
                }
                c.disconnect();
            } catch (Exception ignored) { } // no picture then
            Bitmap got = b;
            runOnUiThread(() -> {
                if (!path.equals(artUrl)) return;
                if (got == null) {
                    artUrl = ""; // not made yet: asked again with the next update
                    return;
                }
                art = PlaybackService.art = got;
                PlaybackService.Now n = PlaybackService.now;
                if (n != null) {
                    n.art = got;
                    PlaybackService.update(this, n);
                }
            });
        });
    }

    @Override protected void onStart() {
        super.onStart();
        DownloadService.goOn(this); // what was still waiting when the app was last closed
    }

    @Override protected void onPause() {
        super.onPause();
        // The page is left running, so sound goes on with the screen off.
        CookieManager.getInstance().flush();
    }

    @Override protected void onStop() {
        super.onStop();
        // The home screen is what is looked at now: the widget hears of what was just played.
        Context app = getApplicationContext();
        if (web != null && shown && Server.owns(server, web.getUrl())) {
            String from = server;
            web.evaluateJavascript("JSON.stringify([localStorage.getItem('me.sfw'),document.documentElement.lang])", said -> {
                ResumeWidget.seen(app, from, said);
                ResumeWidget.update(app);
            });
        } else ResumeWidget.update(app);
    }

    @Override protected void onDestroy() {
        Events.listener = null;
        // Audio kept on the phone plays on without this page: its buttons and notification stay.
        // A newer window of the app may have set its own already: only this one's are taken back.
        if (OfflineAudio.live != null) {
            if (OfflineAudio.live.pageButtons == buttons) OfflineAudio.live.pageButtons = null;
        } else if (PlayerActivity.live == null) {
            if (PlaybackService.buttons == buttons) PlaybackService.buttons = null;
            PlaybackService.update(this, null);
        }
        if (PlayerActivity.live == null) Overlay.hide(); // nobody feeds the lyrics window any more
        io.shutdownNow();
        if (web != null) web.destroy();
        super.onDestroy();
    }
}
