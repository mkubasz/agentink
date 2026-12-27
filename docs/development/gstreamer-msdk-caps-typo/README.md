# GStreamer msdk caps-string fix (`gst-plugin-scanner` CRITICAL)

Runbook for the harmless but noisy GStreamer warning that appears when the Wails
desktop application starts on Pop!_OS / Ubuntu 24.04:

```text
** (gst-plugin-scanner:48): CRITICAL **: 15:43:50.888: _dma_fmt_to_dma_drm_fmts: assertion 'fmt != GST_VIDEO_FORMAT_UNKNOWN' failed
```

## Symptom and impact

The line comes from `gst-plugin-scanner`, the helper process GStreamer spawns to
build its plugin registry cache (`~/.cache/gstreamer-1.0/registry.x86_64.bin`).
The Wails shell itself does not use GStreamer; WebKitGTK initialises GStreamer's
media backend when the WebView starts, which triggers the registry scan. The low
PID inside the parentheses is from WebKitGTK's bubblewrap PID namespace.

The message is printed once per registry (re)build and is otherwise harmless:

- `msdk` elements are registered with rank `NONE`, so auto-plugging never selects
  them (VA-API elements handle playback).
- The only functional effect is that `VUYA` is missing from `msdkh265dec`'s
  DMABuf pad caps (its DRM format would be `AYUV`).

## Root cause

In GStreamer 1.24.x,
`subprojects/gst-plugins-bad/sys/msdk/gstmsdkcaps.c` contains a double space in
the HEVC format list of `_dec_get_static_dma_formats()` (line 1779 in 1.24.2):

```c
"NV12, P010_10LE, YUY2, Y210,  VUYA, Y410, P012_LE, Y212_LE, Y412_LE, BGRA, BGRx"
```

`_strings_to_list()` splits strings with `g_strsplit (strings, ", ", 0)` and does
not strip whitespace. The delimiter `", "` consumes the comma and the first
space, leaving the token `" VUYA"`. `_dma_fmt_to_dma_drm_fmts()` then calls
`gst_video_format_from_string (" VUYA")`, which returns
`GST_VIDEO_FORMAT_UNKNOWN`, and the guard
`g_return_val_if_fail (fmt != GST_VIDEO_FORMAT_UNKNOWN, FALSE)` logs the CRITICAL
and skips the format.

The same double space is also present in `_dec_get_static_raw_formats()`; it is
harmless there because GStreamer's caps parser trims whitespace, but it should be
fixed in the same patch for consistency.

GStreamer upstream fixed the DMA-BUF string in **1.26.0** (single space,
`"Y210, VUYA"`); the 1.24 stable branch still has the typo as of 1.24.12. Ubuntu
24.04 / Pop!_OS 24.04 ships `gstreamer1.0-plugins-bad` **1.24.2-1ubuntu4**, built
against Intel Media SDK `libmfx1` 22.5.4-1 (MFX API 1.35), which takes the static
caps path during `plugin_init`.

## Patch

```diff
--- a/subprojects/gst-plugins-bad/sys/msdk/gstmsdkcaps.c
+++ b/subprojects/gst-plugins-bad/sys/msdk/gstmsdkcaps.c
@@ -1745,7 +1745,7 @@ _dec_get_static_raw_formats (guint codec_id)
     case MFX_CODEC_HEVC:
-      return "NV12, P010_10LE, YUY2, Y210,  VUYA, Y410, P012_LE, "
+      return "NV12, P010_10LE, YUY2, Y210, VUYA, Y410, P012_LE, "
           "Y212_LE, Y412_LE, BGRA, BGRx";
@@ -1776,7 +1776,7 @@ _dec_get_static_dma_formats (guint codec_id)
     case MFX_CODEC_HEVC:
-      return "NV12, P010_10LE, YUY2, Y210,  VUYA, Y410, P012_LE, "
+      return "NV12, P010_10LE, YUY2, Y210, VUYA, Y410, P012_LE, "
           "Y212_LE, Y412_LE, BGRA, BGRx";
```

Optional hardening (not required by the one-line fix): strip each token in
`_strings_to_list()` with `g_strstrip()` so future whitespace typos cannot
silently drop a format.

## Rebuilding the local plugin on Ubuntu 24.04 / Pop!_OS 24.04

The fix was applied locally by rebuilding only `libgstmsdk.so` from the matching
1.24.2 sources and repacking the installed `gstreamer1.0-plugins-bad` package.
All build dependencies can be fetched without root:

```sh
# 1. Matching -dev packages extracted into a local sysroot.
apt-get download libgstreamer1.0-dev libgstreamer-plugins-base1.0-dev \
  libgstreamer-plugins-bad1.0-dev libglib2.0-dev libva-dev libdrm-dev \
  libgudev-1.0-dev libmfx-dev libudev-dev libdw-dev libelf-dev liborc-0.4-dev
mkdir -p sysroot debs
for d in *.deb; do dpkg-deb -x "$d" sysroot/; done

# 2. Sources: GStreamer monorepo tag 1.24.2, directory
#    subprojects/gst-plugins-bad/sys/msdk (plus the internal header
#    gst-libs/gst/va/gstvavideoformat.h, which the -dev package does not install).
#    Patch gstmsdkcaps.c as shown above.

# 3. Compile the sources listed in sys/msdk/meson.build:
#    gstmsdk.c gstmsdkallocator.c gstmsdkcaps.c ... msdk_libva.c
#    gstmsdkallocator_libva.c gstmsdkvp9dec.c gstmsdkvp9enc.c gstmsdkav1dec.c
#    (exclude the *_d3d.c files and gstmsdkav1enc.c, which needs oneVPL/MFX>=2005).
#    CFLAGS: pkg-config cflags from the sysroot (PKG_CONFIG_SYSROOT_DIR=<sysroot>)
#    plus -DGST_USE_UNSTABLE_API -DMFX_DEPRECATED_OFF -DHAVE_CONFIG_H -fPIC -O2
#    and a config.h with:
#      VERSION "1.24.2", PACKAGE "gst-plugins-bad",
#      GST_PACKAGE_NAME "GStreamer Bad Plug-ins",
#      GST_PACKAGE_ORIGIN "https://gstreamer.freedesktop.org",
#      VA_DRIVERS_PATH "/usr/lib/x86_64-linux-gnu/dri",
#      USE_MSDK_VP9_DEC 1, USE_MSDK_VP9_ENC 1, USE_MSDK_AV1_DEC 1,
#      HAVE_MFX_MFXDEFS_H 1
#    Link: pkg-config --libs gstreamer-base-1.0 gstreamer-video-1.0
#    gstreamer-pbutils-1.0 gstreamer-allocators-1.0 gstreamer-codecparsers-1.0
#    gstreamer-va-1.0 libmfx libva libva-drm libdrm gudev-1.0 glib-2.0
#    gobject-2.0 gmodule-2.0, with -L pointing at the dev-package .so symlinks
#    (retargeted to the installed runtime libraries) and
#    -shared -Wl,-soname,libgstmsdk.so.

# 4. Repack the package with the patched library.
apt-get download gstreamer1.0-plugins-bad
dpkg-deb -R gstreamer1.0-plugins-bad_1.24.2-1ubuntu4_amd64.deb pkgroot
install -m 0644 libgstmsdk.so \
  pkgroot/usr/lib/x86_64-linux-gnu/gstreamer-1.0/libgstmsdk.so
# update the usr/lib/x86_64-linux-gnu/gstreamer-1.0/libgstmsdk.so line in
# pkgroot/DEBIAN/md5sums with the new md5, then:
dpkg-deb --root-owner-group -b pkgroot \
  gstreamer1.0-plugins-bad_1.24.2-1ubuntu4_amd64.patched.deb

# 5. Back up the original, install, and force a fresh registry scan.
cp -a /usr/lib/x86_64-linux-gnu/gstreamer-1.0/libgstmsdk.so \
  libgstmsdk.so.orig
sudo dpkg -i gstreamer1.0-plugins-bad_1.24.2-1ubuntu4_amd64.patched.deb
rm -f ~/.cache/gstreamer-1.0/registry.x86_64.bin
```

`apt-get download` needs network access to the configured Ubuntu archive; the
monorepo source was fetched from the `gstreamer/gstreamer` GitHub mirror at tag
`1.24.2` (the GitLab raw endpoint returned 403 here).

## Verification

Run these checks after installing the patched package.

```sh
# Fresh registry scan: must not emit the CRITICAL.
rm -f ~/.cache/gstreamer-1.0/registry.x86_64.bin
gst-inspect-1.0 --print-plugin-auto-install-info >/dev/null 2> /tmp/gst-scan.log
grep -c '_dma_fmt_to_dma_drm_fmts' /tmp/gst-scan.log   # expect 0

# VUYA must be back in msdkh265dec's DMABuf caps as DRM format AYUV.
gst-inspect-1.0 msdkh265dec | grep 'drm-format'
# expect: ..., Y210:0x0100000000000002, AYUV:0x0100000000000002, Y410:...

# Package integrity and installed artifact.
dpkg -V gstreamer1.0-plugins-bad        # no output
sha256sum /usr/lib/x86_64-linux-gnu/gstreamer-1.0/libgstmsdk.so
# compare with the sha256 of the patched libgstmsdk.so built in step 3

# Optional isolated pre-check: scan only the msdk plugin with a fresh registry
# and a temporary plugin directory. With the stock library expect 1 CRITICAL;
# with the patched library expect 0.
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

Observed on the workstation that this runbook was written on (Pop!_OS 24.04,
`gstreamer1.0-plugins-bad` 1.24.2-1ubuntu4, `libmfx1` 22.5.4-1):

- Full fresh-registry scan with the stock plugin: **1** `_dma_fmt_to_dma_drm_fmts`
  CRITICAL; with the patched plugin: **0**.
- The full feature list is unchanged (`gst-inspect-1.0
  --print-plugin-auto-install-info` output identical, 2804 lines on this host);
  only the missing `AYUV` DMABuf format on `msdkh265dec` is restored.
- Isolation scan of `libgstmsdk.so` alone reproduces the issue and the fix.

## Rollback

```sh
sudo apt-get install --reinstall gstreamer1.0-plugins-bad
rm -f ~/.cache/gstreamer-1.0/registry.x86_64.bin
```

Or restore the saved `libgstmsdk.so.orig` over
`/usr/lib/x86_64-linux-gnu/gstreamer-1.0/libgstmsdk.so` as root and remove the
registry cache.

## Notes and gotchas

- A later `apt upgrade` of `gstreamer1.0-plugins-bad` replaces the patched file;
  once a 1.26+ package is available the local patch is no longer needed.
- Deleting `~/.cache/gstreamer-1.0/registry.x86_64.bin` is normal and only forces
  a fresh scan; with the stock plugin restored the CRITICAL appears again once.
- On this workstation `rm` in the interactive shell resolves to
  `~/.local/bin/trash-bin/rm`, which moves deleted files to
  `~/.local/share/Trash`. Use `/usr/bin/rm` when purging temporary build
  artifacts, otherwise they reappear in Trash.
- Running `sudo` non-interactively from an agent required an `SUDO_ASKPASS`
  helper (a small desktop password dialog); remove such a helper afterwards.

## References

- GStreamer `subprojects/gst-plugins-bad/sys/msdk/gstmsdkcaps.c` at tag
  `1.24.2` (buggy) and `1.26.0` (fixed).
- GStreamer Discourse:
  <https://discourse.gstreamer.org/t/dma-fmt-to-dma-drm-fmts-assertion-fmt-gst-video-format-unknown-failed/5399>
- Ubuntu bug report with the same assertion:
  <https://bugs.launchpad.net/ubuntu/+source/gst-plugins-good1.0/+bug/2071644>
