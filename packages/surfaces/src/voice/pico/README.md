# Face detector

The upright face detector uses the [Pico v6 cascade](https://github.com/nenadmarkus/pico/blob/6ed0feb156a66965b0383fa0e1f5cf2573239567/core/facefinder)
by Nenad Markus, distributed under the adjacent MIT license. The file
`facefinder.bin` is the unmodified `core/facefinder` at that commit.
SHA-256: `280b47a50201ab7c62d7efd4203d69d36e4a62c108bf8b702b11a7e8e2f2fae1`.
The TypeScript evaluator reads the little-endian tree layout described in
[the reference implementation](https://github.com/nenadmarkus/pico/blob/6ed0feb156a66965b0383fa0e1f5cf2573239567/core/picornt.c).
