package com.davidho.mediaexplorer;

/** Small rules without Android, so they can be tested. */
final class Rules {
    private Rules() {}

    /** How long the whole file is by the answer; -1 when it does not say. */
    static long whole(int status, long contentLength, String contentRange) {
        if (status == 200) return contentLength;
        if (contentRange == null) return -1;
        try {
            return Long.parseLong(contentRange.substring(contentRange.indexOf('/') + 1));
        } catch (NumberFormatException e) {
            return -1;
        }
    }

    /** How much to shrink a picture while reading it, so both sides stay at least "want" pixels. */
    static int sample(int width, int height, int want) {
        int n = 1;
        while (want > 0 && Math.min(width, height) / (n * 2) >= want) n *= 2;
        return n;
    }

    /** Why nothing may be downloaded: 0 it may, 1 no network, 2 Wi-Fi is wanted. Unmetered counts as Wi-Fi. */
    static int blocked(boolean network, boolean wifi, boolean unmetered, boolean wifiOnly) {
        if (!network) return 1;
        return wifiOnly && !wifi && !unmetered ? 2 : 0;
    }

    /** What to send as If-Range later; "" when the answer names no version. A weak ETag is not allowed there. */
    static String validator(String etag, String lastModified) {
        if (etag != null && !etag.isEmpty() && !etag.startsWith("W/")) return etag;
        return lastModified == null ? "" : lastModified;
    }

    /** Where in the part the answer's bytes belong, having asked from "asked"; -1: not usable. */
    static long writeAt(int status, String contentRange, long asked) {
        if (status == 200) return 0; // the whole file again
        return status == 206 && asked > 0 && contentRange != null && contentRange.startsWith("bytes " + asked + "-") ? asked : -1;
    }

    /** True when the server's own JSON error says a place will never be taken. */
    static boolean placeGone(int status, String body) {
        if (status != 400 && status != 404 && status != 410) return false;
        try {
            return new org.json.JSONObject(body).opt("error") instanceof String;
        } catch (org.json.JSONException e) {
            return false;
        }
    }

    /** A page's accept list as types for the phone's file chooser; empty: any file. Endings like
     * ".srt" have no type the phone knows, so then every file is offered. */
    static String[] mimeTypes(String[] accept) {
        java.util.List<String> out = new java.util.ArrayList<>();
        for (String group : accept == null ? new String[0] : accept) {
            for (String t : group.split(",")) {
                t = t.trim();
                if (t.isEmpty()) continue;
                if (!t.contains("/")) return new String[0];
                out.add(t);
            }
        }
        return out.toArray(new String[0]);
    }
}
