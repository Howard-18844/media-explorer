package com.davidho.mediaexplorer;

import static org.junit.Assert.assertEquals;
import static org.junit.Assert.assertFalse;
import static org.junit.Assert.assertNull;
import static org.junit.Assert.assertTrue;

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
}
