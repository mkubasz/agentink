# Event versioning

Status: built in INK-53 phase 5; phase 6 added the `agents` and `platform` (outbox) contracts. Decision: [ADR 0053](../adr/0053-versioned-integration-events-outbox-and-process-managers.md). Format of the log: [ADR 0005](../adr/0005-event-log-format-and-identifiers.md).

## The rule

The event log is the truth and is never rewritten. A published (integration) event is therefore frozen: its `data` may only grow by optional fields. Any other change creates the next `schema_version` and an upcaster that turns the old payload into the new one while reading.

## On the wire

```json
{"id":"…","type":"SpecChanged","at":"…","project":"agentink","subject":"spec/INK-53","rev":3,"schema_version":2,"data":{…}}
```

- `schema_version` is omitted for version 1. Old lines have none and mean version 1; the writer never emits 0 or 1, so a v1 line today equals a v1 line yesterday.
- `Envelope.Version()` returns the effective version (absent = 1).

## Reading

1. `openHubStores` calls `Store.CheckVersions()`: a read-only pass over every project log. An event whose version is above `Upcasters.Current(type)` fails the start with `*VersionError` (event id, type, version, highest known version, file). Nothing is written, so a downgrade attempt leaves the log as it was.
2. `Store.ReplayAll` upcasts every envelope, one step at a time, before it reaches the bus. Projections and `Apply` functions only ever see the current version.
3. Live reads (SSE, API) get the envelope as it was appended, which is always current.

## Changing an event

1. Add `contracts/events/<context>/v2/<event>.schema.json` and keep v1.
2. Register `Upcasters.Register("<Type>", 1, fn)` where `fn` is pure (no clock, no I/O) and returns the envelope with its new `Data`. The registry stamps the new version.
3. Write the new version from the emitting slice (`SchemaVersion: 2`).
4. Add a golden file for v2; the v1 golden file and the replay fixture stay as they are and must still pass.
5. Add an upcaster test: an unversioned fixture line becomes the v2 shape.

## Safety net

| Check | Where |
|---|---|
| v1 and unversioned lines marshal identically | `internal/platform/eventlog/upcast_test.go` |
| Unknown newer version refused, file untouched | `eventlog/store_test.go`, `internal/app/event_version_test.go` |
| Wire shape of each published event | `<context>/.../events_golden_test.go` + `testdata/*.golden.json` |
| Payload matches its schema, extra fields refused | `contracts/contracts_test.go`, `eventgolden.Check` |
| Old log replays to the same projections | `internal/app/event_replay_test.go` |
