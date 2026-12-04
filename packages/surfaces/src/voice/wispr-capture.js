// AudioContext resamples the microphone to 16 kHz before these mono frames arrive.
class WisprCapture extends AudioWorkletProcessor {
  constructor() {
    super();
    this.packet = new Int16Array(2048);
    this.used = 0;
    this.done = false;
    this.port.onmessage = () => {
      this.done = true;
      if (this.used) this.flush();
      this.port.postMessage(null);
    };
  }
  flush() {
    this.port.postMessage(this.packet, [this.packet.buffer]);
    this.packet = new Int16Array(2048);
    this.used = 0;
  }
  process(inputs) {
    if (this.done) return false;
    for (const sample of inputs[0]?.[0] || []) {
      this.packet[this.used++] = Math.max(-32768, Math.min(32767, Math.round(sample * 32768)));
      if (this.used === this.packet.length) this.flush();
    }
    return true;
  }
}
registerProcessor('wispr-capture', WisprCapture);
