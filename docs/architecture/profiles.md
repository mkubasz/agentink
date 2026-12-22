# Profiles

Architecture note for INK-25 and [ADR 0033](../adr/0033-named-profiles-per-os-user.md).

```
flag --profile > env AGENTINK_PROFILE > <config>/active-profile > "default"      (--data = custom unnamed profile)
                         |
          internal/platform/config.Profile  --->  data / config / state / cache / runtime roots
                         |
   agentink-service (one writer, lock, socket, dynamic loopback port) <--- agentink-cli, Tauri, Wails, GPUI, Web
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
