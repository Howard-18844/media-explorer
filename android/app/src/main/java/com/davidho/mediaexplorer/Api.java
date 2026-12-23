package com.davidho.mediaexplorer;

import android.os.Handler;
import android.os.Looper;
import java.io.ByteArrayOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;
import java.net.HttpURLConnection;
import java.net.URL;
import java.nio.charset.StandardCharsets;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import org.json.JSONException;
import org.json.JSONObject;

/** The server's API as the signed-in page uses it: the same cookie, and its token for writing. */
final class Api {
    static final ExecutorService IO = Executors.newSingleThreadExecutor();
    static final Handler MAIN = new Handler(Looper.getMainLooper());

    final String server, cookie;
    private String token = "";

    Api(String server, String cookie) {
        this.server = server;
        this.cookie = cookie;
    }

    static final class Failed extends IOException {
        final int status;
        final String body; // of the refusal, as far as it was read; "" when there is none

        Failed(int status) {
            this(status, "");
        }

        Failed(int status, String body) {
            super("status " + status);
            this.status = status;
            this.body = body;
        }
    }

    HttpURLConnection open(String path) throws IOException {
        HttpURLConnection c = (HttpURLConnection) new URL(server + path).openConnection();
        c.setConnectTimeout(10_000);
        c.setReadTimeout(30_000); // a sleeping drive takes a while
        c.setInstanceFollowRedirects(false);
        if (cookie != null) c.setRequestProperty("Cookie", cookie);
        return c;
    }

    /** Blocking. The answer as text. */
    String call(String method, String path, String body) throws IOException {
        boolean write = !"GET".equals(method);
        if (write && token.isEmpty()) token = token();
        HttpURLConnection c = open(path);
        try {
            c.setRequestMethod(method);
            if (write) c.setRequestProperty("X-CSRF-Token", token);
            if (body != null) {
                c.setRequestProperty("Content-Type", "application/json");
                c.setDoOutput(true);
                try (OutputStream o = c.getOutputStream()) {
                    o.write(body.getBytes(StandardCharsets.UTF_8));
                }
            }
            int status = c.getResponseCode();
            if (status == 403) token = ""; // signed in anew meanwhile: the next try asks again
            if (status < 200 || status > 299) throw new Failed(status, refusal(c));
            try (InputStream in = c.getInputStream()) {
                return text(in, Integer.MAX_VALUE);
            }
        } finally {
            c.disconnect();
        }
    }

    private static String text(InputStream in, int most) throws IOException {
        ByteArrayOutputStream out = new ByteArrayOutputStream();
        byte[] buf = new byte[8192];
        for (int n; out.size() < most && (n = in.read(buf)) > 0; ) out.write(buf, 0, n);
        return out.toString("UTF-8");
    }

    private static String refusal(HttpURLConnection c) {
        try (InputStream in = c.getErrorStream()) {
            return in == null ? "" : text(in, 4096);
        } catch (IOException e) {
            return "";
        }
    }

    private String token() throws IOException {
        try {
            return new JSONObject(call("GET", "/api/me", null)).optString("csrf");
        } catch (Failed | JSONException e) {
            throw new IOException(e); // not the answer of the call that wanted the token
        }
    }

    static String query(String value) {
        try {
            return java.net.URLEncoder.encode(value, "UTF-8").replace("+", "%20");
        } catch (java.io.UnsupportedEncodingException e) {
            throw new AssertionError(e);
        }
    }

    interface Done {
        void take(String text); // null when it failed
    }

    /** Runs a call in the background and answers on the main thread. */
    void later(String method, String path, String body, Done done) {
        IO.execute(() -> {
            String text = null;
            try {
                text = call(method, path, body);
            } catch (IOException | RuntimeException ignored) { }
            String result = text;
            if (done != null) MAIN.post(() -> done.take(result));
        });
    }
}
