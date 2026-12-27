package dev.agentink.mobile

import androidx.compose.runtime.Composable
import androidx.compose.ui.tooling.preview.Preview
import dev.agentink.mobile.providers.core.DeviceProfile

@Preview(
    name = "7-inch Tablet Portrait (Medium 600x960dp)",
    widthDp = 600,
    heightDp = 960,
    showBackground = true,
)
@Composable
private fun PreviewSevenInchTablet() {
    AgentInkTabletApp(
        hubBaseUrl = "http://127.0.0.1:8090",
        profile = DeviceProfile.TABLET,
    )
}

@Preview(
    name = "10-inch Tablet Landscape (Expanded 960x640dp)",
    widthDp = 960,
    heightDp = 640,
    showBackground = true,
)
@Composable
private fun PreviewTenInchTablet() {
    AgentInkTabletApp(
        hubBaseUrl = "http://127.0.0.1:8090",
        profile = DeviceProfile.TABLET,
    )
}

@Preview(
    name = "13-inch BOOX E-Ink (Large 1280x800dp)",
    widthDp = 1280,
    heightDp = 800,
    showBackground = true,
)
@Composable
private fun PreviewThirteenInchBooxEInk() {
    AgentInkTabletApp(
        hubBaseUrl = "http://127.0.0.1:8090",
        profile = DeviceProfile.EINK_ONYX,
    )
}
