package dev.agentink.mobile.ui.components

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawingPadding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.VerticalDivider
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp

/**
 * Top workspace context bar modeled on AgentInk's `.top-bar`:
 * - Active view title
 * - Project scope selector
 * - Hub connection status pill
 * - Zen Mode toggle (tucks navigation rail to edge handle)
 * - Estate Steward (Zarządca) lavender dock button (single entry point, no duplicate FAB)
 */
@Composable
fun TabletTopContextBar(
    viewTitle: String,
    projects: List<String>,
    selectedProject: String,
    onSelectProject: (String) -> Unit,
    hubStatusLabel: String,
    hubStatusTone: PillTone,
    zenMode: Boolean,
    onToggleZen: () -> Unit,
    stewardOpen: Boolean,
    onToggleSteward: () -> Unit,
    compactControls: Boolean = false,
    modifier: Modifier = Modifier,
) {
    val colors = MaterialTheme.colorScheme
    val extended = LocalAgentInkColors.current
    var projectMenuExpanded by remember { mutableStateOf(false) }

    Column(modifier = modifier.fillMaxWidth().testTag("tablet-topbar")) {
        Surface(
            modifier = Modifier.fillMaxWidth(),
            color = colors.surfaceContainerLow,
            contentColor = colors.onSurface,
            shadowElevation = 0.dp,
        ) {
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .heightIn(min = 56.dp)
                    .padding(horizontal = 16.dp, vertical = 6.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                Text(
                    text = viewTitle,
                    style = MaterialTheme.typography.headlineSmall,
                    color = colors.onSurface,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.semantics { heading() },
                )

                Box {
                    Surface(
                        onClick = { projectMenuExpanded = true },
                        modifier = Modifier.heightIn(min = 40.dp).testTag("topbar-project-selector"),
                        shape = MaterialTheme.shapes.small,
                        color = colors.surfaceContainer,
                        contentColor = colors.onSurface,
                        border = BorderStroke(1.dp, colors.outlineVariant),
                        shadowElevation = 0.dp,
                    ) {
                        Row(
                            modifier = Modifier.padding(horizontal = 12.dp, vertical = 8.dp),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(6.dp),
                        ) {
                            Text(
                                text = selectedProject,
                                style = MaterialTheme.typography.labelMedium,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }
                    }
                    DropdownMenu(
                        expanded = projectMenuExpanded,
                        onDismissRequest = { projectMenuExpanded = false },
                    ) {
                        projects.forEach { project ->
                            DropdownMenuItem(
                                text = { Text(project, style = MaterialTheme.typography.bodyMedium) },
                                onClick = {
                                    projectMenuExpanded = false
                                    onSelectProject(project)
                                },
                            )
                        }
                    }
                }

                StatusPill(
                    text = hubStatusLabel,
                    tone = hubStatusTone,
                    modifier = Modifier.testTag("topbar-hub-status"),
                )

                Box(modifier = Modifier.weight(1f))

                Surface(
                    onClick = onToggleZen,
                    modifier = Modifier.heightIn(min = 44.dp).testTag("topbar-zen-toggle"),
                    shape = MaterialTheme.shapes.small,
                    color = if (zenMode) colors.secondaryContainer else colors.surfaceContainer,
                    contentColor = if (zenMode) colors.onSecondaryContainer else colors.onSurface,
                    border = BorderStroke(1.dp, if (zenMode) colors.primary else colors.outlineVariant),
                    shadowElevation = 0.dp,
                ) {
                    Row(
                        modifier = Modifier.padding(horizontal = 12.dp, vertical = 10.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(6.dp),
                    ) {
                        Icon(
                            painter = painterResource(R.drawable.ic_ui_zen),
                            contentDescription = "Tryb Zen",
                            modifier = Modifier.size(18.dp),
                        )
                        if (!compactControls) {
                            Text(
                                text = if (zenMode) "Wyjdź z Zen" else "Zen",
                                style = MaterialTheme.typography.labelMedium,
                            )
                        }
                    }
                }

                Surface(
                    onClick = onToggleSteward,
                    modifier = Modifier.heightIn(min = 44.dp).testTag("topbar-steward-toggle"),
                    shape = MaterialTheme.shapes.small,
                    color = if (stewardOpen) extended.agent else extended.agentSoft,
                    contentColor = if (stewardOpen) colors.onTertiary else extended.agent,
                    border = BorderStroke(1.dp, extended.agent.copy(alpha = 0.45f)),
                    shadowElevation = 0.dp,
                ) {
                    Row(
                        modifier = Modifier.padding(horizontal = 12.dp, vertical = 10.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(6.dp),
                    ) {
                        Icon(
                            painter = painterResource(R.drawable.ic_ui_steward),
                            contentDescription = "Zarządca Włości",
                            tint = if (stewardOpen) colors.onTertiary else extended.agent,
                            modifier = Modifier.size(18.dp),
                        )
                        if (!compactControls) {
                            Text(
                                text = "Zarządca",
                                style = MaterialTheme.typography.labelMedium,
                            )
                        }
                    }
                }
            }
        }
        HorizontalDivider(thickness = 1.dp, color = colors.outlineVariant)
    }
}

/**
 * Full adaptive tablet shell (`>= 7"`, `sw600dp+`) implementing ADR 0044:
 * - Medium (`600–839dp`): compact vertical navigation rail + single-pane workspace
 * - Expanded (`840–1199dp`): compact vertical navigation rail + 2-pane workspace
 * - Large (`>= 1200dp`): permanent expanded navigation drawer + 2-pane workspace
 * - Zen Mode: tucks navigation into [ZenRailGrip] with tap-to-reveal overlay drawer
 * - Dock Side: supports Left or Right rail/drawer placement for stylus ergonomics
 */
@Composable
fun TabletWorkspaceShell(
    destinations: List<TabletNavDestination>,
    selectedDestination: TabletNavDestination,
    onSelectDestination: (TabletNavDestination) -> Unit,
    projects: List<String>,
    selectedProject: String,
    onSelectProject: (String) -> Unit,
    hubStatusLabel: String,
    hubStatusTone: PillTone,
    dockSide: TabletDockSide = TabletDockSide.Left,
    zenMode: Boolean = false,
    onToggleZen: () -> Unit = {},
    drawerExpandedOverride: Boolean? = null,
    onDrawerExpandedChange: (Boolean) -> Unit = {},
    stewardOpen: Boolean = false,
    onToggleSteward: () -> Unit = {},
    stewardPanel: (@Composable (TabletWindowClass) -> Unit)? = null,
    modifier: Modifier = Modifier,
    content: @Composable (TabletNavigationState) -> Unit,
) {
    var zenOverlayOpen by remember(zenMode) { mutableStateOf(false) }

    Surface(
        modifier = modifier.fillMaxSize().testTag("tablet-shell-root"),
        color = MaterialTheme.colorScheme.background,
    ) {
        BoxWithConstraints(modifier = Modifier.fillMaxSize().safeDrawingPadding()) {
            val windowClass = tabletWindowClassForWidth(maxWidth)
            val navMode = resolveNavigationMode(windowClass, drawerExpandedOverride)
            val navState = TabletNavigationState(
                windowClass = windowClass,
                mode = navMode,
                dockSide = dockSide,
                zenMode = zenMode,
            )

            val toggleDrawerAction = {
                val currentlyExpanded = navMode == TabletNavigationMode.ExpandedDrawer
                onDrawerExpandedChange(!currentlyExpanded)
            }

            val navChrome: @Composable () -> Unit = {
                when (navMode) {
                    TabletNavigationMode.CompactRail -> TabletNavigationRail(
                        destinations = destinations,
                        selectedId = selectedDestination.id,
                        onSelect = onSelectDestination,
                        dockSide = dockSide,
                        onToggleDrawer = toggleDrawerAction,
                    )
                    TabletNavigationMode.ExpandedDrawer -> TabletNavigationDrawer(
                        destinations = destinations,
                        selectedId = selectedDestination.id,
                        onSelect = onSelectDestination,
                        dockSide = dockSide,
                        onToggleDrawer = toggleDrawerAction,
                    )
                }
            }

            Row(modifier = Modifier.fillMaxSize()) {
                if (!zenMode && dockSide == TabletDockSide.Left) {
                    navChrome()
                }

                Column(modifier = Modifier.weight(1f).fillMaxHeight()) {
                    TabletTopContextBar(
                        viewTitle = selectedDestination.label,
                        projects = projects,
                        selectedProject = selectedProject,
                        onSelectProject = onSelectProject,
                        hubStatusLabel = hubStatusLabel,
                        hubStatusTone = hubStatusTone,
                        zenMode = zenMode,
                        onToggleZen = onToggleZen,
                        stewardOpen = stewardOpen,
                        onToggleSteward = onToggleSteward,
                        compactControls = windowClass == TabletWindowClass.Medium,
                    )
                    Row(modifier = Modifier.weight(1f).fillMaxWidth()) {
                        Box(modifier = Modifier.weight(1f).fillMaxHeight()) {
                            content(navState)
                        }
                        if (stewardOpen && stewardPanel != null && windowClass != TabletWindowClass.Medium) {
                            VerticalDivider(thickness = 1.dp, color = LocalAgentInkColors.current.agent.copy(alpha = 0.35f))
                            Surface(
                                modifier = Modifier
                                    .width(320.dp)
                                    .fillMaxHeight()
                                    .testTag("steward-dock-panel"),
                                color = LocalAgentInkColors.current.agentSoft,
                                shadowElevation = 0.dp,
                            ) {
                                stewardPanel(windowClass)
                            }
                        }
                    }
                }

                if (!zenMode && dockSide == TabletDockSide.Right) {
                    navChrome()
                }
            }

            if (stewardOpen && stewardPanel != null && windowClass == TabletWindowClass.Medium) {
                BackHandler(onBack = onToggleSteward)
                Box(
                    modifier = Modifier
                        .fillMaxSize()
                        .background(Color.Black.copy(alpha = 0.25f))
                        .clickable(onClick = onToggleSteward),
                )
                Surface(
                    modifier = Modifier
                        .align(Alignment.CenterEnd)
                        .width(320.dp)
                        .fillMaxHeight()
                        .testTag("steward-dock-panel"),
                    color = LocalAgentInkColors.current.agentSoft,
                    border = BorderStroke(1.dp, LocalAgentInkColors.current.agent.copy(alpha = 0.45f)),
                    shadowElevation = 0.dp,
                ) {
                    stewardPanel(windowClass)
                }
            }

            if (zenMode && !zenOverlayOpen) {
                val gripAlignment = if (dockSide == TabletDockSide.Left) {
                    Alignment.CenterStart
                } else {
                    Alignment.CenterEnd
                }
                ZenRailGrip(
                    onOpen = { zenOverlayOpen = true },
                    modifier = Modifier
                        .align(gripAlignment)
                        .padding(horizontal = 4.dp),
                )
            }

            if (zenMode && zenOverlayOpen) {
                BackHandler(onBack = { zenOverlayOpen = false })
                Box(
                    modifier = Modifier
                        .fillMaxSize()
                        .background(Color.Black.copy(alpha = 0.22f))
                        .semantics { contentDescription = "Schowaj nawigację" }
                        .clickable(onClick = { zenOverlayOpen = false }),
                )
                val overlayAlignment = if (dockSide == TabletDockSide.Left) {
                    Alignment.CenterStart
                } else {
                    Alignment.CenterEnd
                }
                Box(modifier = Modifier.align(overlayAlignment).fillMaxHeight()) {
                    TabletNavigationDrawer(
                        destinations = destinations,
                        selectedId = selectedDestination.id,
                        onSelect = { dest ->
                            zenOverlayOpen = false
                            onSelectDestination(dest)
                        },
                        dockSide = dockSide,
                        onToggleDrawer = { zenOverlayOpen = false },
                    )
                }
            }
        }
    }
}

/**
 * Canonical Material 3 List-Detail / Two-Pane container for `>= 7"` tablets:
 * - On [TabletWindowClass.Medium] (7"–8", `600–839dp`): renders either [listPane] or [detailPane]
 *   with a Back affordance when [showDetailOnMedium] is true.
 * - On [TabletWindowClass.Expanded] (10"–11") and [TabletWindowClass.Large] (12"–13.3"+):
 *   renders both panes side by side separated by a crisp 1dp [VerticalDivider].
 */
@Composable
fun AdaptiveTwoPane(
    windowClass: TabletWindowClass,
    showDetailOnMedium: Boolean,
    onBackFromDetail: () -> Unit,
    listPane: @Composable () -> Unit,
    detailPane: @Composable () -> Unit,
    modifier: Modifier = Modifier,
) {
    Box(modifier = modifier.fillMaxSize()) {
        if (windowClass.supportsTwoPane) {
            val listWeight = if (windowClass == TabletWindowClass.Large) 0.38f else 0.42f
            Row(modifier = Modifier.fillMaxSize().testTag("adaptive-two-pane")) {
                Box(modifier = Modifier.weight(listWeight).fillMaxHeight().testTag("pane-list")) {
                    listPane()
                }
                VerticalDivider(thickness = 1.dp, color = MaterialTheme.colorScheme.outlineVariant)
                Box(modifier = Modifier.weight(1f - listWeight).fillMaxHeight().testTag("pane-detail")) {
                    detailPane()
                }
            }
        } else if (showDetailOnMedium) {
            BackHandler(onBack = onBackFromDetail)
            Column(modifier = Modifier.fillMaxSize().testTag("adaptive-single-detail")) {
                Surface(
                    onClick = onBackFromDetail,
                    modifier = Modifier
                        .padding(horizontal = 16.dp, vertical = 8.dp)
                        .heightIn(min = 44.dp)
                        .testTag("single-pane-back"),
                    shape = MaterialTheme.shapes.small,
                    color = MaterialTheme.colorScheme.surfaceContainer,
                    border = BorderStroke(1.dp, MaterialTheme.colorScheme.outlineVariant),
                    shadowElevation = 0.dp,
                ) {
                    Row(
                        modifier = Modifier.padding(horizontal = 12.dp, vertical = 10.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(6.dp),
                    ) {
                        Icon(
                            painter = painterResource(R.drawable.ic_ui_back),
                            contentDescription = null,
                            modifier = Modifier.size(18.dp),
                        )
                        Text("Wróć do listy", style = MaterialTheme.typography.labelMedium)
                    }
                }
                DottedRule()
                Box(modifier = Modifier.weight(1f).fillMaxWidth().testTag("pane-detail")) {
                    detailPane()
                }
            }
        } else {
            Box(modifier = Modifier.fillMaxSize().testTag("adaptive-single-list")) {
                Box(modifier = Modifier.fillMaxSize().testTag("pane-list")) {
                    listPane()
                }
            }
        }
    }
}
