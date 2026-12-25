# Runs on Colab: writes down one part, whose name is put in place of @PART@.
import json
import os
import subprocess

if "ME" not in globals():
    print("ME-LOST", flush=True)
else:
    try:
        _np = asmr_server.np
        _said = ME.write(_np.frombuffer(subprocess.run(
            ["ffmpeg", "-nostdin", "-v", "error", "-i", "@PART@", "-ac", "1", "-ar", "16000", "-f", "s16le", "-"],
            capture_output=True, check=True).stdout, _np.int16).astype(_np.float32) / 32768)
        print("ME-LINES:" + json.dumps(_said), flush=True)
    except Exception as e:
        print("ME-FAILED:" + type(e).__name__, flush=True)
    finally:
        if os.path.exists("@PART@"):
            os.remove("@PART@")
