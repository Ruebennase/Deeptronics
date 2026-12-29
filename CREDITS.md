# The work of others in Deeptronics

Deeptronics is under the MIT licence (`LICENSE`), except for the parts named here, which keep their own.

## Included

- **Microsoft BASIC for the 6502**, version 1.1, © Microsoft Corporation, MIT licence. Source: <https://github.com/microsoft/BASIC-M6502>. It is in `tools/msbasic/m6502.asm` (licence beside it); the finished ROM is `internal/demos/basic.hex` and part of the circuit "e6 home computer 1977". Our changes and additional commands are in `tools/msbasic/changes.go`.
- **elkjs** 0.12.2, the Eclipse Layout Kernel in JavaScript, Eclipse Public License 2.0. Source: <https://github.com/kieler/elkjs>. Unchanged, in `web/vendor/` (licence beside it). It arranges the circuits.
- **THE ANALOG THING**, an open analog computer, © 2022 Anabrid GmbH, BSD 3-Clause licence (below). Source: <https://github.com/anabrid/the-analog-thing>. The circuits and values of our integrator, summer, inverter, coefficient and comparator (`internal/demos/computing.go`, the "Analog" groups in `parts/`, used in the circuits "f") follow its schematics. The simulation, the drawings and the texts are our own. Deeptronics is not connected with anabrid and does not replace the real device.

## Fetched by Go when building

- [coder/websocket](https://github.com/coder/websocket), © Coder, ISC licence.
- [malgo](https://github.com/gen2brain/malgo), public domain (Unlicense), with [miniaudio](https://miniaud.io) by David Reid, for the sound.

## Ideas and descriptions we built from

- **Bernd Ulmann** ([ulmann-labs.org](https://ulmann-labs.org)): the hourglass attractor on an analog computer (his note "The hourglass attractor") and the sample-and-hold circuit (application note 56). The circuits here were built from these descriptions; the notes themselves are not included.
- **Steve Wozniak's Apple II** of 1977: "e6 home computer 1977" follows its memory map and the way it works, "e7 picture from chips" how it made its picture. No ROM, code or drawing of Apple's is included. Apple II is a trademark of Apple Inc., used only to say what the circuits are modelled on.
- **Edward Lorenz**: the butterfly attractor.
- **M. E. Yalçın, J. A. K. Suykens, J. Vandewalle and S. Özoğuz**, "Families of scroll grid attractors" (International Journal of Bifurcation and Chaos, 2002): the equations behind "c2 three scrolls". The circuit is our own.
- **SPICE** (L. W. Nagel, University of California, Berkeley): the methods of our analog simulation, among them the rule that holds back junction voltages. The code is our own; `docs/simulation.md` lists the papers.
- **Klaus Dormann's** [6502 functional test](https://github.com/Klaus2m5/6502_65C02_functional_tests) (GPL) checked our 6502. It is not included.

## BSD 3-Clause licence of THE ANALOG THING

```
BSD 3-Clause License

Copyright (c) 2022, Anabrid GmbH
All rights reserved.

Redistribution and use in source and binary forms, with or without
modification, are permitted provided that the following conditions are met:

1. Redistributions of source code must retain the above copyright notice, this
   list of conditions and the following disclaimer.

2. Redistributions in binary form must reproduce the above copyright notice,
   this list of conditions and the following disclaimer in the documentation
   and/or other materials provided with the distribution.

3. Neither the name of the copyright holder nor the names of its
   contributors may be used to endorse or promote products derived from
   this software without specific prior written permission.

THIS SOFTWARE IS PROVIDED BY THE COPYRIGHT HOLDERS AND CONTRIBUTORS "AS IS"
AND ANY EXPRESS OR IMPLIED WARRANTIES, INCLUDING, BUT NOT LIMITED TO, THE
IMPLIED WARRANTIES OF MERCHANTABILITY AND FITNESS FOR A PARTICULAR PURPOSE ARE
DISCLAIMED. IN NO EVENT SHALL THE COPYRIGHT HOLDER OR CONTRIBUTORS BE LIABLE
FOR ANY DIRECT, INDIRECT, INCIDENTAL, SPECIAL, EXEMPLARY, OR CONSEQUENTIAL
DAMAGES (INCLUDING, BUT NOT LIMITED TO, PROCUREMENT OF SUBSTITUTE GOODS OR
SERVICES; LOSS OF USE, DATA, OR PROFITS; OR BUSINESS INTERRUPTION) HOWEVER
CAUSED AND ON ANY THEORY OF LIABILITY, WHETHER IN CONTRACT, STRICT LIABILITY,
OR TORT (INCLUDING NEGLIGENCE OR OTHERWISE) ARISING IN ANY WAY OUT OF THE USE
OF THIS SOFTWARE, EVEN IF ADVISED OF THE POSSIBILITY OF SUCH DAMAGE.
```
