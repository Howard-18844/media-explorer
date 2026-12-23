package com.davidho.mediaexplorer;

import static org.junit.Assert.assertEquals;
import static org.junit.Assert.assertNull;

import org.json.JSONArray;
import org.junit.Test;

public class CuesTest {
    @Test public void fileTypes() {
        assertEquals(2, Rules.mimeTypes(new String[]{"image/png, video/mp4"}).length);
        assertEquals(0, Rules.mimeTypes(new String[]{".srt,.vtt", "text/vtt"}).length);
    }

    @Test public void linesAndTimes() {
        Cues c = Cues.parse("WEBVTT\r\n\r\n1\r\n00:00:01.000 --> 00:00:03.000 line:0\r\n<i>one</i> &amp; two\r\n\r\n01:02.500 --> 01:04.000\r\nlater\r\nsecond\r\n");
        assertEquals("", c.at(999));
        assertEquals("one & two", c.at(1000));
        assertEquals("", c.at(3000));
        assertEquals("later\nsecond", c.at(63_000));
        assertEquals("later\nsecond", c.next(1500));
        assertEquals("", c.next(63_000));
    }

    @Test public void theTrackShownUnasked() throws Exception {
        JSONArray t = new JSONArray("[{id:'a',lang:'en',forced:true},{id:'b',lang:'en'},{id:'c',lang:'zh-Hant',default:true}]");
        assertNull(Cues.pick(t, "off"));
        assertEquals("b", Cues.pick(t, "en").optString("id"));
        assertEquals("c", Cues.pick(t, "").optString("id"));
        assertEquals("b", Cues.pick(t, "on").optString("id"));
        assertEquals("/api/subtitle/1?added=2&lang=en&show=both", Cues.url("/api/subtitle/1?added=2", "both", "en"));
    }
}
