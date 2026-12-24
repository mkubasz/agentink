package dev.agentink.mobile.providers.onyx

import dev.agentink.mobile.providers.core.DeviceProfile
import dev.agentink.mobile.providers.core.ProviderBundle
import dev.agentink.mobile.providers.core.RefreshController

class OnyxRefreshController : RefreshController {
    override val supportsEInkModes: Boolean = true
    var fastRefreshEnabled: Boolean = false
        private set

    override fun requestFastRefresh(enabled: Boolean) {
        fastRefreshEnabled = enabled
    }
}

fun createOnyxProviderBundle(): ProviderBundle = ProviderBundle(
    profile = DeviceProfile.EINK_ONYX,
    refreshController = OnyxRefreshController(),
    prefersFlatEInkTheme = true,
)
