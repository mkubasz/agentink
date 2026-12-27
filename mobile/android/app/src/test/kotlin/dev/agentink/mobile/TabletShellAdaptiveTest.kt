package dev.agentink.mobile

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.size
import androidx.compose.ui.Modifier
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertIsSelected
import androidx.compose.ui.test.junit4.v2.createComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.performClick
import androidx.compose.ui.unit.dp
import dev.agentink.mobile.providers.core.DeviceProfile
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w1280dp-h960dp-mdpi")
class TabletShellAdaptiveTest {

    @get:Rule
    val composeRule = createComposeRule()

    @Test
    fun sevenInchMediumTabletUsesCompactRailAndSinglePaneNavigation() {
        composeRule.setContent {
            Box(Modifier.size(width = 600.dp, height = 960.dp)) {
                AgentInkTabletApp(
                    hubBaseUrl = "http://127.0.0.1:8090",
                    profile = DeviceProfile.TABLET,
                )
            }
        }

        composeRule.onNodeWithTag("tablet-nav-rail").assertIsDisplayed()
        composeRule.onNodeWithTag("tablet-nav-drawer").assertDoesNotExist()
        composeRule.onNodeWithTag("nav-item-inbox").assertIsSelected()
        composeRule.onNodeWithTag("adaptive-single-list").assertIsDisplayed()
        composeRule.onNodeWithTag("adaptive-two-pane").assertDoesNotExist()

        // Tap a decision card -> switches to detail pane with back affordance
        composeRule.onNodeWithTag("inbox-card-q-ink50-1").performClick()
        composeRule.onNodeWithTag("adaptive-single-detail").assertIsDisplayed()
        composeRule.onNodeWithTag("single-pane-back").performClick()
        composeRule.onNodeWithTag("adaptive-single-list").assertIsDisplayed()
    }

    @Test
    fun tenInchExpandedTabletUsesCompactRailWithTwoPaneAndToggleableDrawer() {
        composeRule.setContent {
            Box(Modifier.size(width = 900.dp, height = 640.dp)) {
                AgentInkTabletApp(
                    hubBaseUrl = "http://127.0.0.1:8090",
                    profile = DeviceProfile.TABLET,
                )
            }
        }

        composeRule.onNodeWithTag("tablet-nav-rail").assertIsDisplayed()
        composeRule.onNodeWithTag("adaptive-two-pane").assertIsDisplayed()
        composeRule.onNodeWithTag("pane-list").assertIsDisplayed()
        composeRule.onNodeWithTag("pane-detail").assertIsDisplayed()

        // Expand rail into full drawer manually
        composeRule.onNodeWithTag("nav-toggle-drawer").performClick()
        composeRule.onNodeWithTag("tablet-nav-drawer").assertIsDisplayed()

        // Switch destination to Board
        composeRule.onNodeWithTag("nav-item-board").performClick()
        composeRule.onNodeWithTag("view-board").assertIsDisplayed()
        composeRule.onNodeWithTag("adaptive-two-pane").assertIsDisplayed()
    }

    @Test
    fun thirteenInchLargeTabletDefaultsToExpandedDrawerAndSupportsZenAndSteward() {
        composeRule.setContent {
            Box(Modifier.size(width = 1280.dp, height = 800.dp)) {
                AgentInkTabletApp(
                    hubBaseUrl = "http://127.0.0.1:8090",
                    profile = DeviceProfile.EINK_ONYX,
                )
            }
        }

        // Large (>= 1200dp) opens with permanent expanded drawer + 2-pane workspace
        composeRule.onNodeWithTag("tablet-nav-drawer").assertIsDisplayed()
        composeRule.onNodeWithTag("adaptive-two-pane").assertIsDisplayed()

        // Collapse drawer to compact rail
        composeRule.onNodeWithTag("nav-toggle-drawer").performClick()
        composeRule.onNodeWithTag("tablet-nav-rail").assertIsDisplayed()

        // Toggle Zen mode -> hides rail and shows edge grip, tapping grip reveals overlay drawer
        composeRule.onNodeWithTag("topbar-zen-toggle").performClick()
        composeRule.onNodeWithTag("tablet-nav-rail").assertDoesNotExist()
        composeRule.onNodeWithTag("zen-rail-grip").assertIsDisplayed()
        composeRule.onNodeWithTag("zen-rail-grip").performClick()
        composeRule.onNodeWithTag("tablet-nav-drawer").assertIsDisplayed()

        // Select Settings from overlay drawer and toggle dock side + theme
        composeRule.onNodeWithTag("nav-item-settings").performClick()
        composeRule.onNodeWithTag("view-settings").assertIsDisplayed()
        composeRule.onNodeWithTag("setting-dock-right").performClick()
        composeRule.onNodeWithTag("setting-theme-light").performClick()

        // Open Estate Steward panel
        composeRule.onNodeWithTag("topbar-steward-toggle").performClick()
        composeRule.onNodeWithTag("steward-dock-panel").assertIsDisplayed()
        composeRule.onNodeWithTag("steward-close-btn").performClick()
        composeRule.onNodeWithTag("steward-dock-panel").assertDoesNotExist()
    }
}
