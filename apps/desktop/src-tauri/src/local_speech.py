"""Embedded by the desktop. The app supplies the voice ID, pace and text on stdin."""

import sys
import textwrap
from pathlib import Path

import numpy as np
from piper_tts import PiperVoice, SynthesisConfig

ROOT = Path(sys.prefix).parent


def vader_converter():
    import mlx.core as mx
    from mlx_rvc import RVCPipeline
    from mlx_rvc.audio.processing import normalize_audio
    from scipy.signal import resample_poly

    model = RVCPipeline.from_pretrained(
        ROOT / "vader.safetensors", contentvec_path=str(ROOT / "contentvec.safetensors")
    )

    def convert(samples, rate):
        # Piper produces a waveform in memory. MLX's file API would write speech
        # to disk and drops half the frames when combining 50 Hz and 100 Hz data.
        audio = normalize_audio(resample_poly(samples, 16000, rate))
        features = model._extract_contentvec(audio)
        pitch, bins = model._extract_f0(audio, f0_shift=-3)
        frames = np.repeat(features, 2, axis=1)
        n = min(frames.shape[1], len(pitch))
        result, _, _ = model.synthesizer.infer(
            mx.array(frames[:, :n]), mx.array([n]), mx.array(bins[None, :n]),
            mx.array(pitch[None, :n]), mx.array([0])
        )
        return normalize_audio(np.asarray(result).reshape(-1)), model.sample_rate

    return convert


def render(voice, rate, text):
    model = {
        "local:glados": "glados.onnx",
        "local:hal": "hal.onnx",
        "local:vader": "ryan.onnx",
    }[voice]
    speaker = PiperVoice.load(ROOT / model)
    config = SynthesisConfig(length_scale=1 / rate)
    convert = vader_converter() if voice == "local:vader" else None
    # Bound memory even for long text without sentence boundaries.
    for part in textwrap.wrap(text, width=240):
        for chunk in speaker.synthesize(part, config):
            samples, hz = chunk.audio_float_array, chunk.sample_rate
            if convert:
                samples, hz = convert(samples, hz)
            yield samples, hz


if __name__ == "__main__":
    import sounddevice as sd

    for samples, hz in render(sys.argv[1], float(sys.argv[2]), sys.stdin.read()):
        # Generate the next sentence while this one plays. Keep at most one
        # sentence ahead, and wait for the last samples before releasing audio.
        sd.wait()
        sd.play(samples, hz)
    sd.wait()
