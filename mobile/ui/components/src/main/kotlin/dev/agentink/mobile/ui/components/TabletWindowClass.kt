package dev.agentink.mobile.ui.components

import androidx.compose.runtime.Immutable
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp

/**
 * Canonical Material 3 Large-Screen width classes for tablets 7 inches and larger (`>= 600dp`).
 * Phone form factors (`< 600dp`) are explicitly out of scope per ADR 0044.
 */
enum class TabletWindowClass(
    val supportsTwoPane: Boolean,
    val defaultsToExpandedDrawer: Boolean,
) {
    /** 7"–8" tablets (`600dp – 839dp`): compact vertical navigation rail + single-pane content. */
    Medium(supportsTwoPane = false, defaultsToExpandedDrawer = false),

    /** 10"–11" tablets (`840dp – 1199dp`): compact vertical navigation rail + 2-pane List-Detail. */
    Expanded(supportsTwoPane = true, defaultsToExpandedDrawer = false),

    /** 12"–13.3"+ tablets (`>= 1200dp`): permanent expanded navigation drawer + 2-pane workspace. */
    Large(supportsTwoPane = true, defaultsToExpandedDrawer = true),
}

val TabletExpandedBreakpoint: Dp = 840.dp
val TabletLargeBreakpoint: Dp = 1200.dp

fun tabletWindowClassForWidth(width: Dp): TabletWindowClass = when {
    width >= TabletLargeBreakpoint -> TabletWindowClass.Large
    width >= TabletExpandedBreakpoint -> TabletWindowClass.Expanded
    else -> TabletWindowClass.Medium
}

enum class TabletDockSide {
    Left,
    Right,
}

enum class TabletNavigationMode {
    CompactRail,
    ExpandedDrawer,
}

@Immutable
data class TabletNavigationState(
    val windowClass: TabletWindowClass,
    val mode: TabletNavigationMode,
    val dockSide: TabletDockSide,
    val zenMode: Boolean,
)

fun resolveNavigationMode(
    windowClass: TabletWindowClass,
    expandedOverride: Boolean?,
): TabletNavigationMode {
    val expanded = expandedOverride ?: windowClass.defaultsToExpandedDrawer
    return if (expanded) TabletNavigationMode.ExpandedDrawer else TabletNavigationMode.CompactRail
}
