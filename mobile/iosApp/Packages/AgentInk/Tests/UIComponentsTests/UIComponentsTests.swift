import Testing
@testable import UIComponents

@Test func paletteMatchesDesignMdTokens() {
    #expect(AgentInkPalette.primaryHex == 0x3D5C2B)
    #expect(AgentInkPalette.backgroundHex == 0xF8F3E6)
    #expect(AgentInkPalette.foregroundHex == 0x2C2A1D)
}
