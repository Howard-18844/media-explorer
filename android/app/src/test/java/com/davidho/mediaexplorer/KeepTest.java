package com.davidho.mediaexplorer;

import static org.junit.Assert.assertEquals;
import static org.junit.Assert.assertFalse;
import static org.junit.Assert.assertTrue;

import org.json.JSONObject;
import org.junit.Test;

/** The manifest here is a fake with the shape of GET /api/offline/manifest. */
public class KeepTest {
    private static final String FAKE = "{title:'Work',code:'RJ1',version:'v1',cover:'/api/thumb/1?v=512',files:["
        + "{path:'m/w/一.mp3',name:'一.mp3',size:100,mtime:5,durationMs:9,kind:'audio',url:'/api/file/1',subs:[{label:'ja',lang:'ja',url:'/api/subtitle/2',offsetMs:-500}]},"
        + "{path:'m/w/../x',name:'x./..',size:50,mtime:5,kind:'video',url:'/api/file/3',subs:[]},"
        + "{path:'m/w/y',name:'y',size:1,kind:'audio',url:'http://elsewhere/y'}]}";

    @Test public void filesGetNamesOfTheAppsOwn() throws Exception {
        JSONObject w = KeepList.work("m/w", new JSONObject(FAKE));
        assertEquals(150, w.getLong("size"));
        assertEquals(2, w.getJSONArray("files").length());
        String one = w.getJSONArray("files").getJSONObject(0).getString("local");
        assertTrue(one, one.matches("[0-9a-f]{20}\\.mp3"));
        assertTrue(w.getJSONArray("files").getJSONObject(1).getString("local").matches("[0-9a-f]{20}"));
        JSONObject sub = w.getJSONArray("files").getJSONObject(0).getJSONArray("subs").getJSONObject(0);
        assertEquals(-500, sub.getLong("offset"));
        assertEquals(one + ".0.vtt", sub.getString("local"));
    }

    @Test public void goingOnAndSpace() {
        assertEquals(40, KeepList.resume(40, 100));
        assertEquals(0, KeepList.resume(100, 100));
        assertEquals(0, KeepList.resume(140, 100));
        assertTrue(KeepList.fits(KeepList.SPARE + 10, 10));
        assertFalse(KeepList.fits(KeepList.SPARE, 1));
    }
}
