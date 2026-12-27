package dev.agentink.mobile.providers.tablet

import dev.agentink.mobile.providers.core.DeviceProfile
import dev.agentink.mobile.providers.core.NoOpRefreshController
import dev.agentink.mobile.providers.core.ProviderBundle

fun createTabletProviderBundle(): ProviderBundle = ProviderBundle(
    profile = DeviceProfile.TABLET,
    refreshController = NoOpRefreshController,
    prefersFlatEInkTheme = false,
)
