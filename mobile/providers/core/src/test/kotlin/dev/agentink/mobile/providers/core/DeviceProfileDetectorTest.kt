package dev.agentink.mobile.providers.core

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class DeviceProfileDetectorTest {
    @Test
    fun detectsBooxOnyxTablet() {
        val boox = DeviceInfo(
            manufacturer = "ONYX",
            brand = "BOOX",
            model = "Tab X C",
            smallestWidthDp = 960,
        )
        assertEquals(DeviceProfile.EINK_ONYX, detectDeviceProfile(boox))
        val bundle = ProviderBundle(profile = DeviceProfile.EINK_ONYX)
        assertTrue(bundle.prefersFlatEInkTheme)
    }

    @Test
    fun defaultsNonOnyxHardwareToTablet() {
        val pixelTablet = DeviceInfo(
            manufacturer = "Google",
            brand = "google",
            model = "Pixel Tablet",
            smallestWidthDp = 800,
        )
        assertEquals(DeviceProfile.TABLET, detectDeviceProfile(pixelTablet))
        val bundle = ProviderBundle(profile = DeviceProfile.TABLET)
        assertFalse(bundle.prefersFlatEInkTheme)
    }
}
