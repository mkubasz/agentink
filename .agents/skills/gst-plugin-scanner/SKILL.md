---
name: gst-plugin-scanner
description: Use when installing, configuring, or troubleshooting GStreamer's gst-plugin-scanner on an AgentInk Linux development host, including the WebKitGTK/Wails startup CRITICAL `_dma_fmt_to_dma_drm_fmts: assertion 'fmt != GST_VIDEO_FORMAT_UNKNOWN' failed` from the Intel msdk plugin. Covers apt packages, `GST_PLUGIN_SCANNER`/`GST_REGISTRY` settings, registry cache resets, the local msdk package patch, and verification.
---

# GStreamer `gst-plugin-scanner` on Linux dev hosts

`gst-plugin-scanner` is GStreamer's out-of-process plugin loader. It is shipped
by the GStreamer runtime (`libgstreamer1.0-0`) and is spawned automatically to
build the plugin registry cache. The Wails desktop shell does not use GStreamer
directly; WebKitGTK initialises its GStreamer media backend when the WebView
starts, which triggers the scan.

## When to use

- Setting up Pop!_OS / Ubuntu 24.04 for the Wails desktop shell or WebKitGTK.
- Diagnosing a missing scanner (`External plugin loader failed`), a stale plugin
  registry, or unexpected plugin search paths.
- Handling the startup message
  `** (gst-plugin-scanner:...): CRITICAL **: _dma_fmt_to_dma_drm_fmts: assertion 'fmt != GST_VIDEO_FORMAT_UNKNOWN' failed`
  emitted by the Intel `msdk` plugin.

## 1. Install and check the scanner

```sh
# Which package owns the scanner (on Ubuntu/Pop!_OS it is libgstreamer1.0-0)?
dpkg -S /usr/lib/x86_64-linux-gnu/gstreamer1.0/gstreamer-1.0/gst-plugin-scanner

# The CLI tools come from gstreamer1.0-tools.
gst-inspect-1.0 --version
```

If the scanner or `gst-inspect-1.0` is missing, install the runtime, tools and
the plugins needed by the desktop stack:

```sh
sudo apt-get update
sudo apt-get install -y \
  libgstreamer1.0-0 gstreamer1.0-tools \
  gstreamer1.0-plugins-base gstreamer1.0-plugins-good \
  gstreamer1.0-plugins-bad gstreamer1.0-vaapi
```

To build the Wails desktop application itself, also follow
`README.md` (`libgtk-4-dev`, `libwebkitgtk-6.0-dev`, Go, C compiler); those build
dependencies are not needed just to run the scanner.

## 2. Configuration

Usually there is nothing to configure: GStreamer finds the scanner next to
`libgstreamer-1.0.so.0`. Only set environment variables for a specific command or
desktop launcher; do not add them to shell profiles unless the owner asks.

- `GST_PLUGIN_SCANNER_1_0` (fallback `GST_PLUGIN_SCANNER`) — absolute path to
  the scanner binary. Normally leave unset; an invalid value makes plugin
  loading fail with `External plugin loader failed`.
- `GST_REGISTRY_1_0` (fallback `GST_REGISTRY`) — override the registry cache
  file. Default: `$XDG_CACHE_HOME/gstreamer-1.0/registry.<arch>.bin`
  (on this workstation `~/.cache/gstreamer-1.0/registry.x86_64.bin`).
- `GST_PLUGIN_PATH_1_0` — extra plugin directories, scanned before the system
  directory. `GST_PLUGIN_SYSTEM_PATH_1_0` replaces the system plugin directory.
  Prefer temporary per-command values for isolated scans; a global value can
  shadow or duplicate system plugins.
- `GST_DEBUG=GST_PLUGIN_LOADING:6` (or `--gst-debug=GST_PLUGIN_LOADING:6`)
  shows scanner selection and plugin loading; `GST_DEBUG=msdk*:7` shows the
  Intel msdk plugin's `plugin_init` and VA/MFX setup.
- `GST_REGISTRY_FORK=no` runs the scan in-process for debugging; do not use
  `GST_REGISTRY_UPDATE=no` as a general workaround because it hides broken
  registry state instead of fixing it.

## 3. Known WebKitGTK / Wails startup CRITICAL (`msdk` caps typo)

Symptom, once per fresh plugin registry scan:

```text
** (gst-plugin-scanner:48): CRITICAL **: _dma_fmt_to_dma_drm_fmts: assertion 'fmt != GST_VIDEO_FORMAT_UNKNOWN' failed
```

Cause: GStreamer 1.24.x `gst-plugins-bad/sys/msdk/gstmsdkcaps.c` has a double
space in the HEVC format list (`"Y210,  VUYA"`). `_strings_to_list()` splits on
`", "` without trimming, producing the token `" VUYA"`;
`gst_video_format_from_string()` returns `GST_VIDEO_FORMAT_UNKNOWN` and the
guard logs the CRITICAL, skipping the format. It is harmless for playback
(the `msdk` elements have rank `NONE`) but drops `VUYA`/`AYUV` from
`msdkh265dec`'s DMABuf caps. GStreamer upstream fixed this in 1.26.0.

Handling:

1. Preferred: upgrade `gstreamer1.0-plugins-bad` to a GStreamer 1.26+ package
   when available.
2. On Ubuntu 24.04 / Pop!_OS 24.04 (1.24.2 packages), patch `gstmsdkcaps.c` and
   rebuild/repack the local package as documented in
   [`docs/development/gstreamer-msdk-caps-typo/README.md`](../../../docs/development/gstreamer-msdk-caps-typo/README.md).
   Ask the owner before `sudo` system package changes; keep a backup of the
   original `libgstmsdk.so` and clear the registry cache after installing.

## 4. Verification

```sh
# Force a fresh registry scan and check the scanner stderr.
rm -f ~/.cache/gstreamer-1.0/registry.x86_64.bin
gst-inspect-1.0 --print-plugin-auto-install-info >/dev/null 2>/tmp/gst-scan.log
grep -c '_dma_fmt_to_dma_drm_fmts' /tmp/gst-scan.log   # expect 0
rm -f /tmp/gst-scan.log

# After the msdk fix: VUYA must be present as DRM format AYUV.
gst-inspect-1.0 msdkh265dec | grep 'drm-format'
# expect: ..., Y210:0x0100000000000002, AYUV:0x0100000000000002, Y410:...

# If the local package was repacked:
dpkg -V gstreamer1.0-plugins-bad        # no output
```

Isolated check of a single plugin with a throwaway registry and plugin dir
(useful before touching the system package):

```sh
tmp=$(mktemp -d)
mkdir -p "$tmp/plugins"
ln -s /usr/lib/x86_64-linux-gnu/gstreamer-1.0/libgstmsdk.so \
  "$tmp/plugins/libgstmsdk.so"
GST_REGISTRY="$tmp/reg.bin" \
GST_PLUGIN_SYSTEM_PATH_1_0="$tmp/plugins" \
GST_PLUGIN_PATH_1_0="$tmp/plugins" \
  gst-inspect-1.0 --print-plugin-auto-install-info >/dev/null
/usr/bin/rm -rf "$tmp"
```

With the stock plugin expect one CRITICAL; with the patched plugin expect none.
A fresh `./agentink` (or `.bin/desktop/agentink`) start after removing the
registry cache should likewise show no `gst-plugin-scanner` CRITICAL.

## 5. Troubleshooting

| Symptom | Check / fix |
|---|---|
| `External plugin loader failed` | `GST_PLUGIN_SCANNER_1_0`/`GST_PLUGIN_SCANNER` points at a wrong or non-executable path; unset it and verify `dpkg -S gst-plugin-scanner` |
| `gst-inspect-1.0: command not found` | install `gstreamer1.0-tools` |
| msdk `_dma_fmt_to_dma_drm_fmts` CRITICAL | apply the 1.26 upgrade or local `gstmsdkcaps.c` patch above; do not silence with `GST_REGISTRY_UPDATE=no` |
| Old caps/error after installing a new plugin | delete `~/.cache/gstreamer-1.0/registry.x86_64.bin` and rerun `gst-inspect-1.0` |
| Plugin not found in a sandboxed/isolated run | set `GST_PLUGIN_SYSTEM_PATH_1_0` / `GST_PLUGIN_PATH_1_0` to a directory containing the required `.so` files and use a temporary `GST_REGISTRY_1_0` |

## 6. Safety and cleanup

- System package changes (`apt`, `dpkg`, writing `/usr/lib`) require the owner's
  approval and `sudo`.
- Remove throwaway registries and plugin test dirs after debugging. On this
  workstation the interactive `rm` resolves to `~/.local/bin/trash-bin/rm`,
  which moves files to `~/.local/share/Trash`; use `/usr/bin/rm` for temporary
  build/scan artifacts so they do not linger in Trash.
- Never commit build artifacts, temporary `.deb` files, or downloaded headers.
