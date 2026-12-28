# Speech in the client

Status: proposed (INK-67, [ADR 0066](../adr/0066-speech-is-a-client-capability-behind-a-port-with-system-engines-first.md)).

The client core owns a `Speech` port; engines plug in behind it. The hub is not involved, so speech works offline.

Flow: web UI controls (shown by capabilities) -> `Speech` port -> system engine (thin bridge in `mobile/`); an own local model is a later second engine behind the same port. Recognised text goes only to the field the user edits.

| Rule | Why |
|---|---|
| Capabilities (`stt`, `tts`, `offline`, `languages`) drive the UI | an engine may be missing on a device |
| Recognised text goes only into the focused field, never to an agent | dictation is data, as handwriting |
| No audio leaves the device by default | offline and privacy |
| Wails `Mobile.Speak` covers TTS only; recognition needs our own bridge | Wails v3 mobile has no STT API |
