---
status: proposed
date: 2026-12-28
---

# 0066 — Speech is a client capability behind a port, with system engines first

- **Spec:** [INK-67](../specs/INK-67-speech-input-and-output-in-the-client.md) · **Builds on:** [ADR 0061](0061-tablets-host-the-shared-web-ui-and-mobile-keeps-contracts-and-device-bridges.md), [ADR 0062](0062-one-client-core-per-technology-with-thin-platform-layers.md), [ADR 0065](0065-the-local-core-runs-in-the-app-and-a-profile-has-one-home.md)

## Context
The owner wants speech input and output in the AgentInk client itself, usable offline, without a separate tool
such as Whisper. Wails v3 mobile offers text-to-speech but no speech recognition, and its microphone permission
model is documented for desktop only. Own-model engines exist but bring cgo, a model file and a memory cost, and
their Polish quality is unmeasured. The client must also work without the hub (ADR 0065).

## Decision
1. **Speech is a port in the client core** (`Speech`: recognise, speak, stop, capabilities), not a hub feature.
   It never goes through `agentinkd`.
2. **System engines first.** The first engine calls the on-device recognisers and synthesisers of iOS and Android
   through a thin bridge in `mobile/` (ADR 0061), and the OS synthesis on desktop. No model file, no cgo, no new dependency.
3. **An own model comes later behind the same port**, in its own spec and ADR once the system engine's Polish
   quality is measured. Adding it changes no UI and no contract.
4. **The UI is driven by `Capabilities`.** Controls appear only when the engine reports `stt`, `tts` and the languages.
5. **Dictation is data, never an instruction** (as handwriting, brief section 7): text goes into the field the user is
   editing and is never executed or sent to an agent on its own.
6. **Audio stays on the device.** A cloud engine needs a separate decision and a visible switch.

## Consequences
- The bridges are ours to write and test per platform; Wails `Mobile.Speak` covers TTS only.
- Polish quality and on-device availability depend on the OS version and installed language packs, so the spike (INK-67 G1) must run on real devices before the UI work.
- The port keeps room for an own model without rework, at the cost of one extra interface now.

## Alternatives considered
- **Own model first (sherpa-onnx, whisper.cpp):** full control and offline, but cgo, size, memory and an unmeasured Polish result; deferred, not rejected.
- **Cloud recognition:** best accuracy, but audio leaves the device and the client would depend on a network; refused here.
- **Hub-side STT:** breaks on-device, offline recognition and adds latency; refused. (ADR 0071 withdrew the local core; speech stays a client capability on the device.)
