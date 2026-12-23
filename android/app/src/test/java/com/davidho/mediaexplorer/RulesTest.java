package com.davidho.mediaexplorer;

import static org.junit.Assert.assertEquals;
import static org.junit.Assert.assertFalse;
import static org.junit.Assert.assertNull;
import static org.junit.Assert.assertTrue;

import org.json.JSONArray;
import org.json.JSONObject;
import org.junit.Test;

public class RulesTest {
    @Test public void address() {
        assertEquals("http://192.168.1.10:8750", Server.normalize(" 192.168.1.10:8750 "));
        assertEquals("https://media.example.com", Server.normalize("https://Media.Example.com/#/home"));
        for (String bad : new String[]{"", "two words", "ftp://host", "http://", "http://user:pw@host", "javascript:alert(1)"}) {
            assertNull(bad, Server.normalize(bad));
        }
    }

    @Test public void onlyTheServersPagesStayInTheApp() {
        String s = "http://192.168.1.10:8750";
        assertTrue(Server.owns(s, "http://192.168.1.10:8750/#/b/x y【z】"));
        for (String other : new String[]{"http://192.168.1.10:8096/", "https://www.dlsite.com/", "http://192.168.1.10:8750@evil.example/",
            "http://192.168.1.10.evil.example:8750/", "about:blank"}) {
            assertFalse(other, Server.owns(s, other));
        }
    }

    @Test public void mxStoppedByUser() {
        MxResult r = new MxResult(-1, "user", 61_000, 600_000, 0);
        assertTrue(r.hasPlace(-1, 61_000));
        assertFalse(r.finished);
        assertEquals(61_000, r.positionMs);
        assertEquals(600_000, r.durationMs);
    }

    @Test public void mxPlayedToTheEndGivesNoPosition() {
        MxResult r = new MxResult(-1, "playback_completion", -1, 0, 600_000);
        assertTrue(r.finished && r.hasPlace(-1, -1));
        assertEquals(600_000, r.positionMs);
    }

    @Test public void mxThatNeverStartedOrFailedSavesNothing() {
        assertFalse(new MxResult(0, null, -1, 0, 600_000).hasPlace(0, -1));
        assertTrue(new MxResult(1, null, 5, 600_000, 0).failed);
        assertFalse(new MxResult(1, null, 5, 600_000, 0).hasPlace(1, 5));
        assertFalse(new MxResult(-1, "user", -1, 0, 600_000).hasPlace(-1, -1));
    }

    @Test public void followsTheServerToHttps() {
        assertEquals("https://media.example.com", Server.movedTo("http://media.example.com", "https://media.example.com/login"));
        assertEquals("https://media.example.com:8443", Server.movedTo("http://media.example.com:8750", "https://media.example.com:8443/"));
        assertNull(Server.movedTo("http://media.example.com", "https://evil.example.com/"));
        assertNull(Server.movedTo("https://media.example.com", "http://media.example.com/"));
    }

    private static JSONObject place(String path, int at, boolean closed) throws Exception {
        return new JSONObject().put("type", "video").put("path", path).put("positionMs", at).put("closed", closed);
    }

    @Test public void onlyTheNewestPlaceOfAFileWaits() throws Exception {
        JSONArray q = new JSONArray().put(new JSONObject().put("type", "media").put("action", "pause"));
        q = Events.add(q, place("a", 1, false));
        q = Events.add(q, place("b", 2, false));
        q = Events.add(q, place("a", 3, false));
        assertEquals(3, q.length());
        assertEquals("b", q.getJSONObject(1).getString("path"));
        assertEquals(3, q.getJSONObject(2).getInt("positionMs"));
        // That the player was closed must never be lost.
        q = Events.add(Events.add(q, place("a", 4, true)), place("a", 5, false));
        assertEquals(4, q.length());
        assertTrue(q.getJSONObject(2).getBoolean("closed"));
    }

    @Test public void swipeAndTime() {
        assertEquals(90_000, Gestures.swipeSpan(60_000));
        assertEquals(600_000, Gestures.swipeSpan(7_200_000));
        assertEquals("1:02:03", Gestures.time(3_723_000));
        assertEquals("0:09", Gestures.time(9_900));
    }

    @Test public void placesAreOnlyDroppedOnTheServersOwnWord() {
        assertTrue(Rules.placeGone(404, "{\"error\":\"not found\"}"));
        assertTrue(Rules.placeGone(400, "{\"error\":\"not an audio or video file\"}"));
        assertTrue(Rules.placeGone(410, "{\"error\":\"gone\"}"));
        assertFalse(Rules.placeGone(404, "<html>Not here</html>"));
        assertFalse(Rules.placeGone(404, ""));
        assertFalse(Rules.placeGone(404, "{\"message\":\"proxy\"}"));
        assertFalse(Rules.placeGone(302, "{\"error\":\"moved\"}"));
        assertFalse(Rules.placeGone(409, "{\"error\":\"offline\"}"));
    }

    @Test public void coversAreReadAtCardSize() {
        assertEquals(1, Rules.sample(300, 300, 216));
        assertEquals(2, Rules.sample(512, 700, 216));
        assertEquals(4, Rules.sample(1000, 1200, 216));
        assertEquals(1, Rules.sample(-1, -1, 216));
    }

    @Test public void downloadRules() {
        assertEquals(1, Rules.blocked(false, false, false, false));
        assertEquals(2, Rules.blocked(true, false, false, true));
        assertEquals(0, Rules.blocked(true, false, true, true));
        assertEquals(0, Rules.blocked(true, true, false, true));
        assertEquals(0, Rules.blocked(true, false, false, false));
        assertEquals("\"a\"", Rules.validator("\"a\"", "Mon"));
        assertEquals("Mon", Rules.validator("W/\"a\"", "Mon"));
        assertEquals("", Rules.validator(null, null));
        assertEquals(100, Rules.whole(200, 100, null));
        assertEquals(100, Rules.whole(206, 60, "bytes 40-99/100"));
        assertEquals(-1, Rules.whole(206, 60, "bytes 40-99/*"));
        assertEquals(0, Rules.writeAt(200, null, 40));
        assertEquals(40, Rules.writeAt(206, "bytes 40-99/100", 40));
        assertEquals(-1, Rules.writeAt(206, "bytes 0-99/100", 40));
        assertEquals(-1, Rules.writeAt(416, null, 40));
    }
}
