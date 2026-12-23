package com.davidho.mediaexplorer;

/** Small rules without Android, so they can be tested. */
final class Rules {
    private Rules() {}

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
