import SwiftUI

/// Color tokens of `DESIGN.md` ("Leśny zielnik"), generated into `AgentInkTokens` from `00-tokens.css` (INK-64).
public enum AgentInkPalette {
    public static let primaryHex: UInt32 = AgentInkTokens.Light.primary
    public static let primaryForegroundHex: UInt32 = AgentInkTokens.Light.primaryFg
    public static let secondaryHex: UInt32 = AgentInkTokens.Light.secondary
    public static let backgroundHex: UInt32 = AgentInkTokens.Light.bg
    public static let foregroundHex: UInt32 = AgentInkTokens.Light.fg
    public static let cardHex: UInt32 = AgentInkTokens.Light.card
    public static let borderHex: UInt32 = AgentInkTokens.Light.border
    public static let destructiveHex: UInt32 = AgentInkTokens.Light.destructive

    public static let primary = Color(hex: primaryHex)
    public static let primaryForeground = Color(hex: primaryForegroundHex)
    public static let background = Color(hex: backgroundHex)
    public static let foreground = Color(hex: foregroundHex)
    public static let card = Color(hex: cardHex)
    public static let border = Color(hex: borderHex)
    public static let destructive = Color(hex: destructiveHex)
}

public extension Color {
    init(hex: UInt32, alpha: Double = 1.0) {
        let r = Double((hex >> 16) & 0xFF) / 255.0
        let g = Double((hex >> 8) & 0xFF) / 255.0
        let b = Double(hex & 0xFF) / 255.0
        self.init(.sRGB, red: r, green: g, blue: b, opacity: alpha)
    }
}

public struct HubStatusCardView: View {
    public let title: String
    public let subtitle: String

    public init(title: String, subtitle: String) {
        self.title = title
        self.subtitle = subtitle
    }

    public var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            Text(title)
                .font(.headline)
                .foregroundStyle(AgentInkPalette.foreground)
            Text(subtitle)
                .font(.subheadline)
                .foregroundStyle(AgentInkPalette.foreground)
        }
        .padding(16)
        .background(AgentInkPalette.card)
        .overlay(
            RoundedRectangle(cornerRadius: 10)
                .stroke(AgentInkPalette.border, lineWidth: 1)
        )
        .clipShape(RoundedRectangle(cornerRadius: 10))
    }
}
