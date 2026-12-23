package com.davidho.mediaexplorer;

import static org.junit.Assert.assertArrayEquals;
import static org.junit.Assert.assertEquals;
import static org.junit.Assert.assertTrue;

import org.json.JSONObject;
import org.junit.Test;

/** The numbers are those of web/src/lib/soundMath.test.ts. */
public class SoundTest {
    private static SoundSettings profile(String p) throws Exception {
        return SoundSettings.of(new JSONObject("{hearing:{on:true,active:'a',profiles:[{id:'a'," + p + "}]}}"));
    }

    @Test public void neutralByDefaultAndBalanceOnlyTurnsDown() throws Exception {
        assertTrue(SoundMath.chainFor(new SoundSettings(), null, 48000).neutral());
        SoundMath.Chain c = SoundMath.chainFor(SoundSettings.of(new JSONObject("{balanceDb:4}")), null, 48000);
        assertArrayEquals(new double[]{-4, 0, 0}, new double[]{c.leftDb, c.rightDb, c.preDb}, 1e-9);
        assertEquals(6, SoundMath.peakingDb(1000, 1000, 1.41, 6, 48000), 1e-6);
    }

    @Test public void centringStopsAtTheLimit() throws Exception {
        SoundMath.Chain c = SoundMath.chainFor(profile("centreDb:-9"), null, 48000);
        assertArrayEquals(new double[]{0, -6}, new double[]{c.leftDb, c.rightDb}, 1e-9);
    }

    @Test public void trebleComesOffTheBetterEar() throws Exception {
        String flat = "{'500':-60,'1000':-60,'2000':-60,'4000':-60,'8000':";
        SoundSettings s = profile("left:" + flat + "-60},right:" + flat + "-40}");
        double[][] cuts = SoundMath.earCuts(s.profile);
        assertArrayEquals(new double[]{0, 0, 0, 0, 6}, cuts[0], 1e-9);
        for (int i = 0; i < 5; i++) assertEquals(i < 4 ? 2 : 0, Math.round(cuts[1][i]));
        SoundMath.Chain c = SoundMath.chainFor(s, null, 48000);
        assertEquals(-6, SoundMath.earDb(c, 0, 8000, 48000) - SoundMath.earDb(c, 1, 8000, 48000), 0.5);
    }

    @Test public void overlappingFiltersAreFitted() {
        double[] want = {-1, -3, -6, -2, 0};
        double[] g = SoundMath.fitBands(SoundSettings.HEARING_HZ, want, 48000);
        for (int i = 0; i < 5; i++) assertEquals(want[i], SoundMath.bandsDb(SoundSettings.HEARING_HZ[i], SoundSettings.HEARING_HZ, g, 48000), 0.05);
    }

    @Test public void matchingAimsIntoTheComfortRange() throws Exception {
        SoundSettings s = profile("quietDb:-50,loudDb:-30");
        s.matchOn = true;
        assertEquals(-38, SoundMath.matchTarget(s), 1e-9);
        assertEquals(-18, SoundMath.matchFor(s, -20.0), 1e-9);
        assertEquals(0, SoundMath.matchFor(s, null), 1e-9);
    }

    @Test public void filtersRunWithoutStepsOrClipping() throws Exception {
        Filters f = new Filters();
        double[] io = {0.5, -0.5};
        f.frame(io);
        assertArrayEquals(new double[]{0.5, -0.5}, io, 0);
        f.aim(new Filters.Target(SoundMath.chainFor(SoundSettings.of(new JSONObject("{balanceDb:12}")), null, 48000), 48000));
        double last = 0.5;
        for (int i = 0; i < 20000; i++) {
            io[0] = 0.5;
            io[1] = -0.5;
            f.frame(io);
            assertTrue("step", Math.abs(io[0] - last) < 0.02);
            last = io[0];
        }
        assertEquals(0.5 * SoundMath.toGain(-12), io[0], 1e-4);
        assertTrue(Filters.limit(3) <= 1 && Filters.limit(-3) >= -1);
    }
}
