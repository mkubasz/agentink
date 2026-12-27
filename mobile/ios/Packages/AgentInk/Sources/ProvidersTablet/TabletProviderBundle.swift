import ProvidersCore

public func createTabletProviderBundle() -> ProviderBundle {
    ProviderBundle(
        profile: .tablet,
        refreshController: NoOpRefreshController(),
        prefersFlatEInkTheme: false
    )
}
