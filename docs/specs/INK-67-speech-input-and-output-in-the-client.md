---
id: INK-67
title: Speech input and output built into the AgentInk client, system engines first
step: analyst
status: todo
mode: session
level: medium
branch: develop
repo: agentink
created: 2026-12-28
updated: 2026-12-28
tags: [spec/INK-67, area/mobile, area/ui, area/voice]
---
<!-- spec-card -->

# INK-67 — Speech input and output built into the AgentInk client, system engines first

## Summary

The owner wants the AgentInk client itself to offer speech-to-text (STT) and text-to-speech (TTS) on tablets and desktop,
without a separate tool such as Whisper, and later with an own local model. This spec records what the documentation
says (2026-12-28), and decides the shape: a `Speech` port in the client core with a **system engine first** (iOS and
Android on-device recognisers and synthesisers) and a seam for an own model later. The decision is in
[ADR 0066](../adr/0066-speech-is-a-client-capability-behind-a-port-with-system-engines-first.md).

## Findings (documentation lookup, nothing built or run)

| # | Finding | Evidence |
|---|---|---|
| F1 | **Wails v3 mobile has native TTS.** `Mobile.Speak(text)` and `Mobile.StopSpeak()` behave the same on iOS and Android; the changelog lists TTS for both. | wails.io mobile API guide and changelog |
| F2 | **Wails v3 mobile has no STT API.** No speech-recognition call in `application.Mobile`, `application.IOS` or `application.Android`. | same pages, searches for speech recognition and dictation |
| F3 | **A microphone is reachable from the WebView on desktop** through `getUserMedia` and the `Permissions` map on `WebviewWindowOptions`; the docs describe Linux, Windows and macOS, not iOS or Android. | wails.io permissions page |
| F4 | **The platforms have on-device recognisers** (iOS `SFSpeechRecognizer` with on-device mode, Android `SpeechRecognizer`). Wails does not expose them, so a bridge is ours to write. | general knowledge, not checked in Wails docs; needs the spike |
| F5 | **Own-model engines exist** (sherpa-onnx with Go, Kotlin and Swift APIs; whisper.cpp with Go bindings and Core ML on Apple). They need cgo, a model file and tens to hundreds of MiB of memory. | sherpa-onnx and whisper.cpp READMEs |
| F6 | **Polish quality is unknown** for every engine; it must be measured on the owner's dictation. | none yet |

## What

1. A `Speech` port in the client core: `Recognize` (a stream of partial and final text for a language and a consent
   state) and `Speak`/`Stop`, with `Capabilities` (`stt`, `tts`, `offline`, `languages`) reported to the UI.
2. **Engine 1, system engines:** a thin bridge per platform in `mobile/` (ADR 0061 keeps device bridges there) for
   iOS and Android recognition; TTS through Wails `Mobile.Speak` where it fits, or the same bridge.
3. **Desktop:** the same port, system synthesis (and recognition where the OS offers it), or a "not available" capability.
4. **The web UI** gets a microphone control and a "read aloud" control that appear only when `Capabilities` say so.
5. **Own model later:** a second engine behind the same port; adding it must not change the UI or the contracts.

## Constraints

- **Dictation is data, never an instruction** (brief section 7): recognised text lands in the text field the user is editing, is
  never executed, and is never passed to an agent as a command. Same rule as handwriting.
- Audio stays on the device by default; a cloud engine is not part of this spec. Anything that sends audio away
  needs its own decision and a visible switch.
- Microphone use needs the OS permission and, on iOS, usage strings; the app asks at first use, never at start.
- No subprocess and no hub dependency: STT and TTS work offline on the device through the system engine (a client capability; the thin-client rule of ADR 0071 allows it, because speech holds no profile data), so they cannot go
  through `agentinkd`.
- The strict CSP stays; no remote scripts for speech.
- E-ink readers keep their own rules (INK-55 Q5): speech is optional there.

## Out of scope

Wake words, voice commands that run actions, speaker identification, translation, an own-model engine (a later
spec, once the system engine's Polish quality is measured), cloud recognisers.

## Clarify

### Q1. Which languages must dictation support first?
- **A (recommended):** Polish and English, switchable per profile.
- B: Polish only.
- C: every language the OS offers.

### Q2. Recognised text: where does it go?
- **A (recommended):** into the focused text field only, editable before sending; never auto-submitted.
- B: auto-send on a pause.

### Q3. Desktop scope?
- **A (recommended):** the same port with system synthesis, recognition only if the OS offers it offline; otherwise hidden.
- B: mobile only in this spec.

### Answers (owner, in chat, 2026-12-28)

Q1 A (Polish and English, switchable per profile), Q2 A (text into the focused field, editable, never auto-sent), Q3 A (same port on desktop; STT only where the OS offers it offline, otherwise hidden).

## Plan

1. **Spike (needs devices):** on an Android tablet and an iPad, check `SpeechRecognizer` / `SFSpeechRecognizer` for
   Polish, on-device mode, latency, and offline behaviour; record results in the Log. Decide bridge shape.
2. Define the `Speech` port, `Capabilities` and a fake engine in the client core; table tests.
3. Android bridge and iOS bridge in `mobile/`; permission flow; contract fixture for `Capabilities`.
4. Web UI controls behind `Capabilities`, with the dictation-is-data rule covered by a test.
5. Desktop engine or "not available" capability.
6. Document the seam for an own model and open the follow-up spec when the Polish quality is measured.

## Gate rows

| Row | Check |
|---|---|
| G1 | Spike report: Polish recognition result, on-device availability and latency on one Android tablet and one iPad, or the stated reason a device was missing |
| G2 | The `Speech` port has a fake engine and the UI controls appear only when `Capabilities` allow |
| G3 | Recognised text never leaves the text field: a test shows no agent prompt or command is built from it |
| G4 | No audio is sent off the device; no new network permission is added |
| G5 | `just gate` and `just mobile-check` stay green |

## Log

- 2026-12-28 — opened at the analyst step with ADR 0066 (docs only). The owner first asked whether Wails supports STT and
  TTS; the lookup found TTS only (F1, F2). The owner then asked for local-model STT, then for speech built into the
  client without a tool like Whisper, and chose "system first, own model later". Nothing was built or run.
- 2026-12-28 — the owner answered Q1–Q3 in chat, all as recommended.
