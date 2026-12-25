package com.davidho.mediaexplorer;

import static org.junit.Assert.assertEquals;
import static org.junit.Assert.assertFalse;
import static org.junit.Assert.assertNull;
import static org.junit.Assert.assertTrue;

import org.json.JSONException;
import org.junit.Test;

public class WidgetTest {
    @Test public void linksAsThePageWritesThem() {
        assertEquals("#/i/media/Movies/%E6%97%A5%E6%9C%AC%20%231", WidgetData.link("media/Movies/日本 #1"));
        assertEquals("#/i/a/100%25%20%2B%3F", WidgetData.link("a/100% +?"));
        assertEquals("#/b/Music", WidgetData.link("Music"));
    }

    @Test public void onlyPlacesInThePage() {
        assertTrue(WidgetData.isLink(WidgetData.SURPRISE));
        assertFalse(WidgetData.isLink("http://elsewhere/"));
        assertFalse(WidgetData.isLink("@elsewhere"));
        assertFalse(WidgetData.isLink(null));
    }

    @Test public void theFirstThatIsNotBlocked() throws JSONException {
        WidgetData.Item it = WidgetData.first("[{\"entry\":{\"name\":\"x.mp3\",\"blocked\":true}},"
            + "{\"entry\":{\"name\":\"02.mp3\",\"label\":\"Two\",\"path\":\"Lib/W/02.mp3\",\"thumb\":\"/api/art/3?k=a\"},"
            + "\"folder\":\"Lib/W\",\"folderName\":\"W\",\"positionMs\":30000,\"durationMs\":120000}]");
        assertEquals("W", it.title);
        assertEquals("Two", it.file);
        assertEquals("#/i/Lib/W", it.link);
        assertEquals(90000, it.leftMs);
        assertEquals(25, it.percent);
        assertFalse(it.offline);
    }

    @Test public void titlesWithoutTheCode() throws JSONException {
        assertEquals("古書店の猫", title("RJ01900004 古書店の猫"));
        assertEquals("Title", title("[rj345678]_Title"));
        assertEquals("RJ01900002", title("RJ01900002"));
    }

    private static String title(String folder) throws JSONException {
        return WidgetData.first("[{\"entry\":{},\"folderName\":\"" + folder + "\"}]").title;
    }

    @Test public void hiddenWhileSfwIsNotKnown() {
        String now = WidgetData.owner("http://a", "s=1");
        assertTrue(WidgetData.hidden(false, null, now));
        assertFalse(WidgetData.hidden(false, now, now));
        assertTrue(WidgetData.hidden(true, now, now));
        assertTrue(WidgetData.hidden(false, now, WidgetData.owner("http://b", "s=1")));
        assertTrue(WidgetData.hidden(false, now, WidgetData.owner("http://a", "s=2")));
        assertTrue(WidgetData.hidden(false, now, WidgetData.owner("http://a", null)));
    }

    @Test public void nothingInProgress() throws JSONException {
        assertNull(WidgetData.first("[]"));
    }

    @Test public void time() {
        assertEquals("0:05", WidgetData.time(5999));
        assertEquals("12:34", WidgetData.time(754000));
        assertEquals("1:02:03", WidgetData.time(3723000));
    }
}
