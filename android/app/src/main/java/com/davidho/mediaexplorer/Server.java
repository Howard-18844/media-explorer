package com.davidho.mediaexplorer;

import java.net.URI;
import java.util.Locale;

/** The server's address: what the user types, and which pages belong to it. */
final class Server {
    private Server() {}

    /** Turns "192.168.1.10:8750" or a full address into "http://192.168.1.10:8750"; null when it is neither. */
    static String normalize(String typed) {
        String s = typed == null ? "" : typed.trim();
        if (s.isEmpty() || s.contains(" ")) return null;
        if (!s.contains("://")) s = "http://" + s;
        // Only the part up to the path matters, and what follows may hold characters URI rejects.
        int slash = s.indexOf('/', s.indexOf("://") + 3);
        if (slash > 0) s = s.substring(0, slash);
        try {
            URI u = new URI(s);
            String scheme = u.getScheme().toLowerCase(Locale.ROOT);
            if (!(scheme.equals("http") || scheme.equals("https")) || u.getHost() == null || u.getUserInfo() != null) return null;
            return scheme + "://" + u.getHost().toLowerCase(Locale.ROOT) + (u.getPort() > 0 ? ":" + u.getPort() : "");
        } catch (Exception e) {
            return null;
        }
    }

    /** The address to use from now on when the server sends http visitors to https on the same host; else null. */
    static String movedTo(String server, String url) {
        String to = normalize(url == null ? null : url.replace(" ", "%20"));
        if (server == null || to == null || !server.startsWith("http://") || !to.startsWith("https://")) return null;
        return host(server).equals(host(to)) ? to : null;
    }

    private static String host(String address) {
        return URI.create(address).getHost();
    }

    /** True when url is a page of the server; only those run in the app and reach the phone's functions. */
    static boolean owns(String server, String url) {
        return server != null && url != null && url.contains("://") && server.equals(normalize(url.replace(" ", "%20")));
    }
}
