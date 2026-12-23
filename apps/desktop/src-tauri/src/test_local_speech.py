"""Exercise the embedded script without voice packs, Python dependencies or audio."""

import io
import sys
from types import SimpleNamespace

script = sys.argv[1]
sys.argv = ["-c", "local:glados", "1"]
events = []


def synthesize(text, config):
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
assert models == ["glados.onnx", "hal.onnx"] and events[-1] == ("finish", "hello")

sys.stdin = io.StringIO("fail")
try:
    exec(script, {"__name__": "__main__"})
except OSError as error:
    assert str(error) == "device disconnected"
else:
    raise AssertionError("device failure reported as successful playback")
