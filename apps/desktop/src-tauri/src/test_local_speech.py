"""Exercise the embedded script without voice packs, Python dependencies or audio."""

import io
import sys
from types import SimpleNamespace

script = sys.argv[1]
sys.argv = ["-c", "local:glados", "1"]
events = []
length_scales = []


def synthesize(text, config):
    length_scales.append(config.length_scale)
    for word in text.split():
        events.append(("render", word))
        yield SimpleNamespace(audio_float_array=word, sample_rate=22050)


class Device:
    playing = None

    def play(self, samples, hz, blocking=False):
        assert self.playing is None and hz == 22050
        if samples == "fail":
            raise OSError("device disconnected")
        events.append(("play", samples))
        self.playing = samples
        if blocking:
            self.wait()

    def wait(self):
        if self.playing:
            events.append(("finish", self.playing))
            self.playing = None


models = []


def load(path):
    models.append(path.name)
    return SimpleNamespace(synthesize=synthesize)


sys.modules["numpy"] = SimpleNamespace()
sys.modules["piper_tts"] = SimpleNamespace(
    PiperVoice=SimpleNamespace(load=load),
    SynthesisConfig=SimpleNamespace,
)
sys.modules["sounddevice"] = Device()
sys.stdin = io.StringIO("one two")
exec(script, {"__name__": "__main__"})
assert events == [
    ("render", "one"), ("play", "one"), ("render", "two"),
    ("finish", "one"), ("play", "two"), ("finish", "two"),
], events

sys.argv[1] = "local:hal"
sys.stdin = io.StringIO("hello")
exec(script, {"__name__": "__main__"})
assert length_scales == [1, 1]
assert models == ["glados.onnx", "hal.onnx"] and events[-1] == ("finish", "hello")

sys.stdin = io.StringIO("fail")
try:
    exec(script, {"__name__": "__main__"})
except OSError as error:
    assert str(error) == "device disconnected"
else:
    raise AssertionError("device failure reported as successful playback")

# Use scalar stand-ins to check the contour and the unvoiced embedding
# without requiring MLX or model files on CI.
engine = {"__name__": "test"}
exec(script, engine)
sys.modules["mlx_rvc.f0.processing"] = SimpleNamespace(f0_to_coarse=round)
sys.modules["numpy"].maximum = max
pitch = engine["vader_pitch"]
assert pitch(0) == (0, 1)
assert pitch(135) == (90, 90)
assert 90 < pitch(270)[0] < 140

events.clear()
sys.modules["numpy"].pad = lambda samples, padding: (samples, padding)
engine["vader_converter"] = lambda: lambda samples, hz: (samples, 48000)
chunks = list(engine["render"]("local:vader", 2, "one two"))
assert models[-1] == "ryan.onnx"
assert length_scales[-1] == 1.25 / 2
assert chunks == [("one", 48000), (("two", (4320, 0)), 48000)], chunks
