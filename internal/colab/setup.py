# Runs on Colab: gets the ASMR model ready. Again does no harm.
import subprocess
import sys

if "ME" not in globals():
    if subprocess.run(["nvidia-smi", "-L"], capture_output=True).returncode:
        print("ME-NOCARD", flush=True)
        sys.exit(3)
    subprocess.run([sys.executable, "-m", "pip", "install", "-q", "--disable-pip-version-check",
                    "faster-whisper==1.2.1", "ctranslate2==4.9.5", "onnxruntime==1.32.0", "nvidia-cublas-cu12",
                    "nvidia-cudnn-cu12>=9,<10", "opencc-python-reimplemented==0.1.7"], check=True)
    import ctypes
    import glob
    import site

    # The model's program looks for NVIDIA's libraries by name only.
    for base in site.getsitepackages() + [site.getusersitepackages()]:
        for lib in ("cublas", "cudnn"):
            left = sorted(glob.glob(f"{base}/nvidia/{lib}/lib/*.so*"))
            for _ in range(3):  # they need each other, in no order that is written down
                failed = []
                for f in left:
                    try:
                        ctypes.CDLL(f, mode=ctypes.RTLD_GLOBAL)
                    except OSError:
                        failed.append(f)
                left = failed
    if "." not in sys.path:
        sys.path.insert(0, ".")
    import asmr_server

    asmr_server.fetch()
    _me = asmr_server.Listener(10**9, "float16")
    _me.write(asmr_server.np.zeros(asmr_server.RATE, asmr_server.np.float32))  # the card has to work too
    ME = _me
print("ME-READY", flush=True)
