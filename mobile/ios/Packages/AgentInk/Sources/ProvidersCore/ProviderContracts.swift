import Foundation

public enum DeviceProfile: String, Sendable, Equatable {
    case tablet
    case eInkOnyx
}

public struct DeviceInfo: Sendable, Equatable {
    public let manufacturer: String
    public let brand: String
    public let model: String
    public let smallestWidthDp: Int

    public init(manufacturer: String, brand: String, model: String, smallestWidthDp: Int) {
        self.manufacturer = manufacturer
        self.brand = brand
        self.model = model
        self.smallestWidthDp = smallestWidthDp
    }
}

public protocol RefreshController: Sendable {
    var supportsEInkModes: Bool { get }
    func requestFastRefresh(_ enabled: Bool)
}

public struct NoOpRefreshController: RefreshController {
    public let supportsEInkModes: Bool = false

    public init() {}

    public func requestFastRefresh(_ enabled: Bool) {}
}

public struct ProviderBundle: Sendable {
    public let profile: DeviceProfile
    public let refreshController: any RefreshController
    public let prefersFlatEInkTheme: Bool

    public init(
        profile: DeviceProfile,
        refreshController: any RefreshController = NoOpRefreshController(),
        prefersFlatEInkTheme: Bool? = nil
    ) {
        self.profile = profile
        self.refreshController = refreshController
        self.prefersFlatEInkTheme = prefersFlatEInkTheme ?? (profile == .eInkOnyx)
    }
}

public func detectDeviceProfile(_ info: DeviceInfo) -> DeviceProfile {
    let vendor = "\(info.manufacturer) \(info.brand)".lowercased()
    if vendor.contains("onyx") || vendor.contains("boox") {
        return .eInkOnyx
    }
    return .tablet
}
