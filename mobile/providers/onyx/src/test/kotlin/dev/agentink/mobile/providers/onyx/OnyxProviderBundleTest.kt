package dev.agentink.mobile.providers.onyx

import dev.agentink.mobile.providers.core.DeviceProfile
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class OnyxProviderBundleTest {
    @Test
    fun createsEInkCapableOnyxBundle() {
        val bundle = createOnyxProviderBundle()
        assertEquals(DeviceProfile.EINK_ONYX, bundle.profile)
        assertTrue(bundle.prefersFlatEInkTheme)
        assertTrue(bundle.refreshController.supportsEInkModes)

        val controller = bundle.refreshController as OnyxRefreshController
        assertFalse(controller.fastRefreshEnabled)
        controller.requestFastRefresh(true)
        assertTrue(controller.fastRefreshEnabled)
    }
}
