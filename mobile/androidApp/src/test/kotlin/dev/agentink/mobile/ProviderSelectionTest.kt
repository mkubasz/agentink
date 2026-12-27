package dev.agentink.mobile

import dev.agentink.mobile.providers.core.DeviceInfo
import dev.agentink.mobile.providers.core.DeviceProfile
import dev.agentink.shared.HubConfig
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class ProviderSelectionTest {
    @Test
    fun selectsOnyxBundleOnBooxHardware() {
        val bundle = selectProviderBundle(
            DeviceInfo(manufacturer = "ONYX", brand = "BOOX", model = "Tab X C", smallestWidthDp = 960),
        )
        assertEquals(DeviceProfile.EINK_ONYX, bundle.profile)
        assertTrue(bundle.refreshController.supportsEInkModes)
    }

    @Test
    fun selectsTabletBundleOnStandardAndroidHardwareAndConnectsToSharedModule() {
        val bundle = selectProviderBundle(
            DeviceInfo(manufacturer = "Google", brand = "google", model = "Pixel Tablet", smallestWidthDp = 800),
        )
        assertEquals(DeviceProfile.TABLET, bundle.profile)
        assertEquals("http://127.0.0.1:8090", HubConfig("http://127.0.0.1:8090/").normalizedBaseUrl)
    }
}
