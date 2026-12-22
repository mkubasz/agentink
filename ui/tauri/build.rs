#[path = "src/sidecar.rs"]
mod sidecar;

use std::{env, path::PathBuf, process::Command};

fn main() {
    let target = env::var("TARGET").unwrap();
    let paths = sidecar::staging_paths(&target).expect("unsupported AgentInk sidecar target");
    let root = PathBuf::from(env::var_os("CARGO_MANIFEST_DIR").unwrap());
    for path in [
        "cmd",
        "internal",
        "contracts",
        "go.mod",
        "go.sum",
        "skills_embed.go",
        ".agents/skills",
    ] {
        println!("cargo:rerun-if-changed=../../{path}");
    }
    println!("cargo:rerun-if-changed=src/sidecar.rs");
    println!("cargo:rerun-if-env-changed=GO");
    println!("cargo:rerun-if-env-changed=AGENTINK_BUILD_VERSION");
    let version = env::var("AGENTINK_BUILD_VERSION").unwrap_or_else(|_| "dev".into());
    let go = env::var_os("GO").unwrap_or_else(|| "go".into());
    let os = if target.contains("windows") {
        "windows"
    } else if target.contains("darwin") {
        "darwin"
    } else {
        "linux"
    };
    let arch = if target.starts_with("aarch64") {
        "arm64"
    } else {
        "amd64"
    };
    for (name, path) in ["agentink-service", "agentink-cli"].into_iter().zip(paths) {
        let status = Command::new(&go)
            .current_dir("../..")
            .env("GOOS", os)
            .env("GOARCH", arch)
            .env("CGO_ENABLED", "1")
            .args([
                "build",
                "-ldflags",
                &format!("-X main.Version={version}"),
                "-o",
            ])
            .arg(root.join(&path))
            .arg(format!("./cmd/{name}"))
            .status()
            .expect("Go is required to stage the AgentInk sidecars");
        assert!(status.success(), "failed to build {name} for {target}");
        println!("cargo:rerun-if-changed={path}");
    }
    tauri_build::build();
}
