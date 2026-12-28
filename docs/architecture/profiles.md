# Profiles

Architecture note for INK-49 and [ADR 0043](../adr/0043-named-profiles-per-os-user.md).

> **Terminology note (2026-12-28):** "profile" here is an **instance** in the model of
> [`users-profiles-and-local-core`](users-profiles-and-local-core.md): OS user, instance (this note), user, profile (world plus
> domain). The word changes to `instance` when INK-49 is built.

```
flag --profile > env AGENTINK_PROFILE > <config>/active-profile > "default"      (--data = custom unnamed profile)
                         |
          internal/platform/config.Profile  --->  data / config / state / cache / runtime roots
                         |
   agentinkd (one writer, lock, socket, dynamic loopback port) <--- agentink-cli, Tauri, Wails, GPUI, Web
```

- **Roots:** `$XDG_{DATA,CONFIG,STATE,CACHE}_HOME/agentink/profiles/<name>/` and
  `$XDG_RUNTIME_DIR/agentink/profiles/<name>/` for the socket and the endpoint file.
- **Isolation:** a profile never reads another profile's roots; the lock is taken on the resolved data
  directory, so two names pointing at one root are refused.
- **Concurrency:** one hub per profile, several profiles at once; closing a window never stops a hub used
  by another client.
- **Preview:** a temporary directory profile, removed on exit, never the stored choice.
- **Import:** staged copy into an unused profile, compare event counts and checksums, refuse a populated target.
- **Relation to Server:** unchanged; one profile per service instance, selected explicitly.
