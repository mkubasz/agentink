package dev.agentink.mobile.providers.core

enum class DeviceProfile {
    TABLET,
    EINK_ONYX,
}

data class DeviceInfo(
    val manufacturer: String,
    val brand: String,
    val model: String,
    val smallestWidthDp: Int,
)

interface RefreshController {
    val supportsEInkModes: Boolean
    fun requestFastRefresh(enabled: Boolean)
}

object NoOpRefreshController : RefreshController {
    override val supportsEInkModes: Boolean = false
    override fun requestFastRefresh(enabled: Boolean) = Unit
}

data class ProviderBundle(
    val profile: DeviceProfile,
    val refreshController: RefreshController = NoOpRefreshController,
    val prefersFlatEInkTheme: Boolean = profile == DeviceProfile.EINK_ONYX,
)

fun detectDeviceProfile(info: DeviceInfo): DeviceProfile {
    val vendor = "${info.manufacturer} ${info.brand}".lowercase()
    return if ("onyx" in vendor || "boox" in vendor) {
        DeviceProfile.EINK_ONYX
    } else {
        DeviceProfile.TABLET
    }
}
