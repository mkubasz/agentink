package dev.agentink.mobile.providers.tablet

import dev.agentink.mobile.providers.core.DeviceProfile
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Test

class TabletProviderBundleTest {
    @Test
    fun buildsStandardTabletBundle() {
        val bundle = createTabletProviderBundle()
        assertEquals(DeviceProfile.TABLET, bundle.profile)
        assertFalse(bundle.refreshController.supportsEInkModes)
        assertFalse(bundle.prefersFlatEInkTheme)
    }
}
