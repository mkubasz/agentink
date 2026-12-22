//! Build-time inputs to Tauri's bundle.externalBin, not installed executable names.

/// Return the hub and CLI paths relative to the Tauri project for a Cargo target.
pub fn staging_paths(target: &str) -> Option<[String; 2]> {
    let (arch, platform) = target.split_once('-')?;
    if !matches!(arch, "x86_64" | "aarch64") {
        return None;
    }
    let suffix = match platform {
        "unknown-linux-gnu" | "apple-darwin" => "",
        "pc-windows-msvc" => ".exe",
        _ => return None,
    };
    Some(["agentink-service", "agentink-cli"].map(|name| format!("binaries/{name}-{target}{suffix}")))
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn uses_target_not_host() {
        for arch in ["x86_64", "aarch64"] {
            for os in ["unknown-linux-gnu", "apple-darwin", "pc-windows-msvc"] {
                let target = format!("{arch}-{os}");
                let [hub, cli] = staging_paths(&target).unwrap();
                let ext = if os.contains("windows") { ".exe" } else { "" };
                assert_eq!(hub, format!("binaries/agentink-service-{target}{ext}"));
                assert_eq!(cli, format!("binaries/agentink-cli-{target}{ext}"));
            }
        }
    }

    #[test]
    fn rejects_unrecognized_targets() {
        for target in ["", "x86_64", "wasm32-unknown-unknown", "../apple-darwin"] {
            assert!(staging_paths(target).is_none());
        }
    }
}
