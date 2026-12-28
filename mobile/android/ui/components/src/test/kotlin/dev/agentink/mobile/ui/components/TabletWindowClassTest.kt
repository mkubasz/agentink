package dev.agentink.mobile.ui.components

import androidx.compose.ui.graphics.Color
import androidx.compose.ui.unit.dp
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class TabletWindowClassTest {
    @Test
    fun classifiesSevenInchThroughThirteenInchTablets() {
        assertEquals(TabletWindowClass.Medium, tabletWindowClassForWidth(600.dp))
        assertEquals(TabletWindowClass.Medium, tabletWindowClassForWidth(839.dp))
        assertEquals(TabletWindowClass.Expanded, tabletWindowClassForWidth(840.dp))
        assertEquals(TabletWindowClass.Expanded, tabletWindowClassForWidth(900.dp))
        assertEquals(TabletWindowClass.Expanded, tabletWindowClassForWidth(1199.dp))
        assertEquals(TabletWindowClass.Large, tabletWindowClassForWidth(1200.dp))
        assertEquals(TabletWindowClass.Large, tabletWindowClassForWidth(1280.dp))
    }

    @Test
    fun enablesTwoPaneAtExpandedAndLargeOnly() {
        assertFalse(TabletWindowClass.Medium.supportsTwoPane)
        assertTrue(TabletWindowClass.Expanded.supportsTwoPane)
        assertTrue(TabletWindowClass.Large.supportsTwoPane)
    }

    @Test
    fun resolvesNavigationModeDefaultsAndOverrides() {
        assertEquals(
            TabletNavigationMode.CompactRail,
            resolveNavigationMode(TabletWindowClass.Medium, expandedOverride = null),
        )
        assertEquals(
            TabletNavigationMode.CompactRail,
            resolveNavigationMode(TabletWindowClass.Expanded, expandedOverride = null),
        )
        assertEquals(
            TabletNavigationMode.ExpandedDrawer,
            resolveNavigationMode(TabletWindowClass.Large, expandedOverride = null),
        )
        assertEquals(
            TabletNavigationMode.ExpandedDrawer,
            resolveNavigationMode(TabletWindowClass.Expanded, expandedOverride = true),
        )
        assertEquals(
            TabletNavigationMode.CompactRail,
            resolveNavigationMode(TabletWindowClass.Large, expandedOverride = false),
        )
    }

    @Test
    fun appearancesMatchDesignMdAndHighContrastEInk() {
        val light = colorSchemeForAppearance(AgentInkAppearance.Light)
        assertEquals(AgentInkPalette.Background, light.background)
        assertEquals(AgentInkPalette.Primary, light.primary)

        val night = colorSchemeForAppearance(AgentInkAppearance.Night)
        assertEquals(AgentInkPalette.NightBackground, night.background)
        assertEquals(AgentInkPalette.NightPrimary, night.primary)

        val eink = colorSchemeForAppearance(AgentInkAppearance.EInkMonochrome)
        assertEquals(Color.White, eink.background)
        assertEquals(Color.Black, eink.primary)
        assertEquals(Color.Black, eink.onBackground)
    }
}
