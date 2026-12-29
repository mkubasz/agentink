// swift-tools-version: 6.0
import PackageDescription

let agentInkModules: [(name: String, dependencies: [String])] = [
    ("ProvidersCore", []),
    ("ProvidersTablet", ["ProvidersCore"]),
    ("UIComponents", []),
    ("HubConnection", ["Shared", "UIComponents"]),
]

let deadStripShared: [LinkerSetting] = [.unsafeFlags(["-Xlinker", "-dead_strip"])]

let package = Package(
    name: "AgentInk",
    platforms: [.iOS(.v18), .macOS(.v15)],
    products: agentInkModules.map { .library(name: $0.name, targets: [$0.name]) },
    targets: [.binaryTarget(name: "Shared", path: "Frameworks/Shared.xcframework")] + agentInkModules.flatMap { module -> [Target] in
        [
            .target(
                name: module.name,
                dependencies: module.dependencies.map { .target(name: $0) },
                linkerSettings: module.dependencies.contains("Shared") ? deadStripShared : []
            ),
            .testTarget(
                name: "\(module.name)Tests",
                dependencies: [.target(name: module.name)]
            ),
        ]
    }
)
