package com.davidho.mediaexplorer;

import android.content.Context;
import androidx.annotation.OptIn;
import androidx.media3.common.C;
import androidx.media3.common.audio.AudioProcessor;
import androidx.media3.common.audio.BaseAudioProcessor;
import androidx.media3.common.util.UnstableApi;
import androidx.media3.exoplayer.DefaultRenderersFactory;
import androidx.media3.exoplayer.audio.AudioSink;
import androidx.media3.exoplayer.audio.DefaultAudioSink;
import java.nio.ByteBuffer;

/**
 * Runs the sound settings over what the player decodes. It stays in the chain for stereo and mono
 * even when nothing is set, copying bytes as they are: the sink asks only at a jump whether a
 * processor is wanted, and a moved slider must be heard at once.
 */
@OptIn(markerClass = UnstableApi.class)
final class SoundProcessor extends BaseAudioProcessor {
    private final Filters filters = new Filters();
    private final double[] frame = new double[2];
    private SoundSettings settings = new SoundSettings();
    private Double lufs;
    private int rate = 48000;

    /** A renderers factory whose sound goes through this processor. */
    DefaultRenderersFactory renderers(Context c) {
        return new DefaultRenderersFactory(c) {
            @Override protected AudioSink buildAudioSink(Context context, boolean floatOutput, boolean outputParams) {
                // Float output would go around every processor.
                return new DefaultAudioSink.Builder(context).setAudioProcessors(new AudioProcessor[]{SoundProcessor.this})
                    .setEnableAudioOutputPlaybackParameters(outputParams).build();
            }
        }.setEnableDecoderFallback(true);
    }

    synchronized void set(SoundSettings s, Double loudness) {
        settings = s;
        lufs = loudness;
        filters.aim(new Filters.Target(SoundMath.chainFor(s, lufs, rate), rate));
    }

    @Override protected synchronized AudioFormat onConfigure(AudioFormat in) {
        boolean pcm = in.encoding == C.ENCODING_PCM_16BIT || in.encoding == C.ENCODING_PCM_FLOAT;
        if (!pcm || in.channelCount < 1 || in.channelCount > 2) return AudioFormat.NOT_SET;
        return new AudioFormat(in.sampleRate, 2, in.encoding); // mono too, so balance works
    }

    @Override protected synchronized void onFlush() {
        if (inputAudioFormat.sampleRate > 0) {
            rate = inputAudioFormat.sampleRate;
            filters.aim(new Filters.Target(SoundMath.chainFor(settings, lufs, rate), rate));
            filters.reset(rate);
        }
    }

    @Override public void queueInput(ByteBuffer in) {
        int channels = inputAudioFormat.channelCount;
        boolean floats = inputAudioFormat.encoding == C.ENCODING_PCM_FLOAT;
        int size = floats ? 4 : 2;
        int frames = in.remaining() / (size * channels);
        // Nothing in: the empty buffer of both sides is one and the same, which can't be copied to itself.
        if (frames == 0) return;
        ByteBuffer out = replaceOutputBuffer(frames * size * 2);
        if (channels == 2 && filters.idle()) {
            out.put(in);
        } else {
            for (int i = 0; i < frames; i++) {
                frame[0] = floats ? in.getFloat() : in.getShort() / 32768.0;
                frame[1] = channels == 1 ? frame[0] : floats ? in.getFloat() : in.getShort() / 32768.0;
                if (!filters.idle()) filters.frame(frame);
                for (int ear = 0; ear < 2; ear++) {
                    if (floats) out.putFloat((float) frame[ear]);
                    else out.putShort((short) Math.max(-32768, Math.min(32767, Math.round(frame[ear] * 32768))));
                }
            }
        }
        out.flip();
    }
}
