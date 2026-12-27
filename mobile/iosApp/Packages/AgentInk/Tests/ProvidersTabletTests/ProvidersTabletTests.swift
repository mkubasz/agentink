import Testing
@testable import ProvidersTablet

@Test func tabletProviderBundleDisablesEInkModes() {
    let bundle = createTabletProviderBundle()
    #expect(bundle.profile == .tablet)
    #expect(!bundle.refreshController.supportsEInkModes)
    #expect(!bundle.prefersFlatEInkTheme)
}
