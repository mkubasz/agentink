package dev.agentink.mobile

import dev.agentink.mobile.providers.core.DeviceProfile
import dev.agentink.mobile.ui.components.AgentInkAppearance
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class TabletDestinationsTest {
    @Test
    fun placesWorkFirstAcrossTenDestinationsWithPinnedSettings() {
        val destinations = buildAgentInkDestinations(
            openInboxCount = 3,
            activeMissionsCount = 1,
            pendingOrdersCount = 2,
            activeScoutCount = 1,
        )
        assertEquals(10, destinations.size)
        assertEquals(
            listOf(
                "inbox",
                "board",
                "missions",
                "orders",
                "village",
                "world",
                "scout",
                "knowledge",
                "plans",
                "settings",
            ),
            destinations.map { it.id },
        )
        assertEquals(3, destinations.first().badgeCount)
        assertTrue(destinations.last().pinnedFooter)
    }

    @Test
    fun selectsMonochromeForOnyxAndLightParchmentForStandardTablet() {
        assertEquals(
            AgentInkAppearance.EInkMonochrome,
            defaultAppearanceForProfile(DeviceProfile.EINK_ONYX),
        )
        assertEquals(
            AgentInkAppearance.Light,
            defaultAppearanceForProfile(DeviceProfile.TABLET),
        )
    }
}
