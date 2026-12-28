package dev.agentink.mobile.ui.components

import org.junit.Assert.assertEquals
import org.junit.Test

class AgentInkPaletteTest {
    @Test
    fun matchesDesignMdHerbariumTokens() {
        assertEquals(0xFF3D5C2B.toInt(), AgentInkPalette.Primary.value.shr(32).toInt())
        assertEquals(0xFFF8F3E6.toInt(), AgentInkPalette.Background.value.shr(32).toInt())
        assertEquals(0xFF2C2A1D.toInt(), AgentInkPalette.Foreground.value.shr(32).toInt())
    }
}
