import Testing
@testable import ProvidersCore

@Test func detectsBooxOnyxProfile() {
    let boox = DeviceInfo(manufacturer: "ONYX", brand: "BOOX", model: "Tab X C", smallestWidthDp: 960)
    #expect(detectDeviceProfile(boox) == .eInkOnyx)
    #expect(ProviderBundle(profile: .eInkOnyx).prefersFlatEInkTheme)
}

@Test func defaultsToTabletForAppleIPad() {
    let ipad = DeviceInfo(manufacturer: "Apple", brand: "Apple", model: "iPad Pro", smallestWidthDp: 834)
    #expect(detectDeviceProfile(ipad) == .tablet)
    #expect(!ProviderBundle(profile: .tablet).prefersFlatEInkTheme)
}
