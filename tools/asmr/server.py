"""Writes Chinese subtitles for Japanese voices, for media-explorer.

Runs on a PC with an NVIDIA card. media-explorer sends it the sound in parts of
about five minutes and gets back timed lines. The model is chickenrice0721's
whisper-large-v2-translate-zh-v0.2-st (Apache-2.0), voices are found with
TransWithAI's Whisper-Vad-EncDec-ASMR (MIT). Start it with start.bat.
"""
import argparse
import email.parser
import email.policy
import io
import ipaddress
import json
import os
import site
import sys
import threading
import time
import wave
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

HERE = os.path.dirname(os.path.abspath(__file__))
RATE = 16000
MOST = 64 << 20  # bytes; five minutes are 10 MB
PATH = "/v1/audio/transcriptions"
# Pinned, so that what is downloaded is what was tested.
MODELS = (
    ("chickenrice", "chickenrice0721/whisper-large-v2-translate-zh-v0.2-st-ct2", "2a896581429aa8100eaa5586bc36a5b3011871bc", None),
    ("vad", "TransWithAI/Whisper-Vad-EncDec-ASMR-onnx", "6ac29e2cbf2f4f8e9b639861766a8639dd666e9c", ["model.onnx", "model_metadata.json"]),
)

# NVIDIA's libraries come as Python packages; Windows has to be told where.
for base in site.getsitepackages():
    for lib in ("cublas", "cudnn"):
        d = os.path.join(base, "nvidia", lib, "bin")
        if os.path.isdir(d):
            os.add_dll_directory(d)
            os.environ["PATH"] = d + os.pathsep + os.environ["PATH"]

import numpy as np  # noqa: E402


def fetch():
    """Downloads the models the first time."""
    from huggingface_hub import snapshot_download

    for name, repo, revision, only in MODELS:
        folder = os.path.join(HERE, "models", name)
        done = os.path.join(folder, ".done-" + revision)
        if os.path.exists(done):
            continue
        print(f"Downloading {repo} (once)...", flush=True)
        snapshot_download(repo, revision=revision, local_dir=folder, allow_patterns=only)
        open(done, "w").close()


class Voices:
    """Finds where somebody speaks, also in whispers."""

    FRAME = RATE // 50  # 20 ms
    CHUNK = RATE * 30

    def __init__(self):
        import onnxruntime
        from faster_whisper.feature_extractor import FeatureExtractor

        options = onnxruntime.SessionOptions()
        options.intra_op_num_threads = 8
        self.net = onnxruntime.InferenceSession(
            os.path.join(HERE, "models", "vad", "model.onnx"), options, providers=["CPUExecutionProvider"])
        self.input = self.net.get_inputs()[0].name
        self.features = FeatureExtractor(feature_size=80)

    def chances(self, sound):
        out = []
        for at in range(0, len(sound), self.CHUNK):
            piece = np.zeros(self.CHUNK, np.float32)
            part = sound[at:at + self.CHUNK]
            piece[:len(part)] = part
            mel = self.features(piece, padding=0)[None, :, :3000].astype(np.float32)
            said = self.net.run(None, {self.input: mel})[0][0]
            out.append((1 / (1 + np.exp(-said)))[:-(-len(part) // self.FRAME)])
        return np.concatenate(out) if out else np.zeros(0)

    def find(self, sound):
        return stretches(self.chances(sound), len(sound) / RATE)


def stretches(chances, length, yes=0.5, no=0.35, shortest=0.3, pause=0.1, pad=0.2):
    """Turns chances per 20 ms into [start, end] seconds of speech."""
    rest, least = round(pause * 50), round(shortest * 50)
    found, start, quiet = [], None, None
    for i, p in enumerate(list(chances) + [0.0] * (rest + 1)):
        if start is None:
            if p >= yes:
                start, quiet = i, None
        elif p >= no:
            quiet = None
        else:
            quiet = i if quiet is None else quiet
            if i - quiet >= rest:
                if quiet - start >= least:
                    found.append((start / 50, quiet / 50))
                start = None
    out = []
    for a, b in found:
        a, b = max(0.0, a - pad), min(length, b + pad)
        if out and a <= out[-1][1]:
            out[-1][1] = b
        else:
            out.append([a, b])
    return out


def pieces(speech, longest=29.0, gap=3.0):
    """Groups speech into stretches of sound the model hears in one go. The
    sound between is left as it is, so the times stay right."""
    out = []
    for a, b in speech:
        while b - a > longest:  # nobody pauses: cut anyway
            out.append([[a, a + longest]])
            a += longest
        if out and a - out[-1][-1][1] <= gap and b - out[-1][0][0] <= longest:
            out[-1].append([a, b])
        else:
            out.append([[a, b]])
    return out


def fit(start, end, speech):
    """Moves a line's ends out of the silence around it."""
    inside = [s for s in speech if s[1] > start and s[0] < end]
    if not inside:
        return None
    return max(start, inside[0][0]), min(end, inside[-1][1])


class Listener:
    """The model. It leaves the graphics card when nobody has asked for a while."""

    def __init__(self, rest_after, compute):
        self.lock = threading.Lock()
        self.rest_after, self.compute = rest_after, compute
        self.model = None
        self.loaded = False
        self.used = 0.0
        self.voices = Voices()
        import opencc

        self.traditional = opencc.OpenCC("s2twp")
        threading.Thread(target=self._rest, daemon=True).start()

    def _wake(self):
        if self.model is None:
            from faster_whisper import WhisperModel

            self.model = WhisperModel(
                os.path.join(HERE, "models", "chickenrice"), device="cuda", compute_type=self.compute)
        elif not self.loaded:
            self.model.model.load_model()
        self.loaded = True

    def _rest(self):
        while True:
            time.sleep(15)
            with self.lock:
                if self.loaded and time.time() - self.used > self.rest_after:
                    self.model.model.unload_model()
                    self.loaded = False
                    print("Resting: the graphics card is free.", flush=True)

    def write(self, sound):
        with self.lock:
            speech = self.voices.find(sound)
            trial = len(sound) <= 2 * RATE  # the app's Test: the card has to work too
            if trial:
                speech = [[0, len(sound) / RATE]]
            lines = []
            if speech:
                self._wake()
            for group in pieces(speech):
                begin, end = group[0][0], group[-1][1]
                said, _ = self.model.transcribe(
                    sound[int(begin * RATE):int(end * RATE)], language="ja", task="translate", beam_size=5,
                    repetition_penalty=1.1, max_initial_timestamp=30.0, condition_on_previous_text=False,
                    vad_filter=False)
                for s in said:
                    at = fit(begin + s.start, begin + s.end, group)
                    text = self.traditional.convert(s.text.strip())
                    if at and text:
                        lines.append({"start": round(at[0], 3), "end": round(at[1], 3), "text": text})
            self.used = time.time()
            return [] if trial else lines


def form(kind, body):
    """The fields of a multipart form, as bytes."""
    head = b"Content-Type: " + kind.encode("latin-1") + b"\r\n\r\n"
    message = email.parser.BytesParser(policy=email.policy.HTTP).parsebytes(head + body)
    if not message.is_multipart():
        raise ValueError("not a form")
    return {p.get_param("name", header="content-disposition"): p.get_payload(decode=True) for p in message.iter_parts()}


def read_wav(data):
    with wave.open(io.BytesIO(data)) as w:
        if (w.getframerate(), w.getnchannels(), w.getsampwidth()) != (RATE, 1, 2):
            raise ValueError("not 16 kHz mono sound")
        return np.frombuffer(w.readframes(w.getnframes()), np.int16).astype(np.float32) / 32768


def handler(listener):
    class Handler(BaseHTTPRequestHandler):
        timeout = 60

        def answer(self, code, what):
            body = json.dumps(what, ensure_ascii=False).encode()
            self.send_response(code)
            self.send_header("Content-Type", "application/json; charset=utf-8")
            self.send_header("Content-Length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)

        def home(self):
            """Only the home network is answered."""
            a = ipaddress.ip_address(self.client_address[0])
            a = getattr(a, "ipv4_mapped", None) or a
            # 100.64/10 is Tailscale's.
            return a.is_private or a.is_loopback or (a.version == 4 and a in ipaddress.ip_network("100.64.0.0/10"))

        def do_GET(self):
            if self.home():
                self.answer(200, {"ok": True, "model": "chickenrice"})

        def do_POST(self):
            if not self.home():
                self.close_connection = True
                return
            size = int(self.headers.get("Content-Length") or 0)
            if self.path != PATH or not 0 < size <= MOST:
                self.close_connection = True
                return self.answer(404 if self.path != PATH else 413, {"error": "not here, or too big"})
            try:
                fields = form(self.headers.get("Content-Type", ""), self.rfile.read(size))
                if fields.get("task") != b"translate" or fields.get("language") != b"ja":
                    return self.answer(422, {"error": "this model only writes Chinese for Japanese voices"})
                sound = read_wav(fields["file"])
            except (KeyError, ValueError, EOFError, wave.Error) as e:
                return self.answer(400, {"error": str(e)})
            began = time.time()
            try:
                lines = listener.write(sound)
            except Exception as e:  # the card may be full: said, and tried again later
                print("Failed:", e, flush=True)
                return self.answer(500, {"error": "the model failed"})
            took = time.time() - began
            print(f"{len(sound) / RATE:.0f} s of sound in {took:.1f} s, {len(lines)} lines", flush=True)
            self.answer(200, {"language": "zh-hant", "duration": len(sound) / RATE, "segments": lines})

        def log_message(self, *_):
            pass

    return Handler


def main():
    p = argparse.ArgumentParser()
    p.add_argument("--port", type=int, default=8790)
    p.add_argument("--rest-after", type=int, default=600, help="seconds without work before the card is freed")
    p.add_argument("--compute", default="float16", help="float16, or int8_float16 for a card with less memory")
    a = p.parse_args()
    fetch()
    server = ThreadingHTTPServer(("0.0.0.0", a.port), handler(Listener(a.rest_after, a.compute)))
    server.daemon_threads = True
    print(f"Ready on port {a.port}. Leave this window open; close it to stop.", flush=True)
    try:
        server.serve_forever()
    except KeyboardInterrupt:
        sys.exit(0)


if __name__ == "__main__":
    main()
