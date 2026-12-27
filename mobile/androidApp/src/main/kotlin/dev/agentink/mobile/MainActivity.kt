package dev.agentink.mobile

import android.app.Activity
import android.content.Context
import android.content.ContextWrapper
import android.os.Build
import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalView
import androidx.core.view.WindowCompat
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.isCtrlPressed
import androidx.compose.ui.input.key.key
import androidx.compose.ui.input.key.onPreviewKeyEvent
import androidx.compose.ui.input.key.type
import dev.agentink.mobile.providers.core.DeviceInfo
import dev.agentink.mobile.providers.core.DeviceProfile
import dev.agentink.mobile.providers.core.ProviderBundle
import dev.agentink.mobile.providers.core.detectDeviceProfile
import dev.agentink.mobile.providers.onyx.createOnyxProviderBundle
import dev.agentink.mobile.providers.tablet.createTabletProviderBundle
import dev.agentink.mobile.ui.components.AgentInkAppearance
import dev.agentink.mobile.ui.components.AgentInkTheme
import dev.agentink.mobile.ui.components.PillTone
import dev.agentink.mobile.ui.components.TabletDockSide
import dev.agentink.mobile.ui.components.TabletWorkspaceShell
import dev.agentink.shared.HubConfig

fun selectProviderBundle(info: DeviceInfo): ProviderBundle =
    when (detectDeviceProfile(info)) {
        DeviceProfile.EINK_ONYX -> createOnyxProviderBundle()
        DeviceProfile.TABLET -> createTabletProviderBundle()
    }

fun defaultAppearanceForProfile(profile: DeviceProfile): AgentInkAppearance =
    when (profile) {
        DeviceProfile.EINK_ONYX -> AgentInkAppearance.EInkMonochrome
        DeviceProfile.TABLET -> AgentInkAppearance.Light
    }

class MainActivity : ComponentActivity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        enableEdgeToEdge()
        val deviceInfo = DeviceInfo(
            manufacturer = Build.MANUFACTURER.orEmpty(),
            brand = Build.BRAND.orEmpty(),
            model = Build.MODEL.orEmpty(),
            smallestWidthDp = resources.configuration.smallestScreenWidthDp,
        )
        val providerBundle = selectProviderBundle(deviceInfo)
        val defaultHub = HubConfig(baseUrl = "http://127.0.0.1:8090")

        setContent {
            AgentInkTabletApp(
                hubBaseUrl = defaultHub.normalizedBaseUrl,
                profile = providerBundle.profile,
            )
        }
    }
}

@Composable
fun AgentInkTabletApp(
    hubBaseUrl: String,
    profile: DeviceProfile,
    modifier: Modifier = Modifier,
) {
    var appearance by rememberSaveable { mutableStateOf(defaultAppearanceForProfile(profile)) }
    var dockSide by rememberSaveable { mutableStateOf(TabletDockSide.Left) }
    var zenMode by rememberSaveable { mutableStateOf(false) }
    var stewardOpen by rememberSaveable { mutableStateOf(false) }
    var drawerExpandedOverride by rememberSaveable { mutableStateOf<Boolean?>(null) }
    var selectedDestinationId by rememberSaveable { mutableStateOf(AgentInkDestinationId.Inbox.id) }

    val projects = remember { listOf("Wszystkie projekty", "agentink", "unbrainrot-app", "aiwatcher") }
    var selectedProject by rememberSaveable { mutableStateOf("agentink") }

    var decisions by remember { mutableStateOf(sampleDraftDecisions()) }
    val specs = remember { sampleDraftSpecs() }
    val missions = remember { sampleDraftMissions() }

    val openInboxCount = decisions.count { it.confirmedKey == null }
    val activeMissionsCount = missions.count { it.status == "running" }
    val destinations = remember(openInboxCount, activeMissionsCount) {
        buildAgentInkDestinations(
            openInboxCount = openInboxCount,
            activeMissionsCount = activeMissionsCount,
            pendingOrdersCount = 2,
            activeScoutCount = 1,
        )
    }
    val selectedDestination = destinations.firstOrNull { it.id == selectedDestinationId } ?: destinations.first()

    val shortcutModifier = Modifier.onPreviewKeyEvent { event ->
        if (event.type != KeyEventType.KeyDown) return@onPreviewKeyEvent false
        if (event.isCtrlPressed && event.key == Key.Backslash) {
            zenMode = !zenMode
            return@onPreviewKeyEvent true
        }
        val mapped = when (event.key) {
            Key.One -> AgentInkDestinationId.Inbox
            Key.Two -> AgentInkDestinationId.Board
            Key.Three -> AgentInkDestinationId.Missions
            Key.Four -> AgentInkDestinationId.Orders
            Key.Five -> AgentInkDestinationId.Village
            Key.Six -> AgentInkDestinationId.World
            Key.Seven -> AgentInkDestinationId.Scout
            Key.Eight -> AgentInkDestinationId.Knowledge
            Key.Nine -> AgentInkDestinationId.Plans
            Key.Comma -> AgentInkDestinationId.Settings
            else -> null
        }
        if (mapped != null) {
            selectedDestinationId = mapped.id
            true
        } else {
            false
        }
    }

    val view = LocalView.current
    val darkSystemIcons = appearance != AgentInkAppearance.Night
    DisposableEffect(view, darkSystemIcons) {
        view.context.findActivity()?.window?.let { window ->
            WindowCompat.getInsetsController(window, view).run {
                isAppearanceLightStatusBars = darkSystemIcons
                isAppearanceLightNavigationBars = darkSystemIcons
            }
        }
        onDispose {}
    }

    AgentInkTheme(appearance = appearance) {
        Box(modifier = modifier.fillMaxSize().then(shortcutModifier)) {
            TabletWorkspaceShell(
                destinations = destinations,
                selectedDestination = selectedDestination,
                onSelectDestination = { selectedDestinationId = it.id },
                projects = projects,
                selectedProject = selectedProject,
                onSelectProject = { selectedProject = it },
                hubStatusLabel = "draft · lokalny",
                hubStatusTone = PillTone.Sage,
                dockSide = dockSide,
                zenMode = zenMode,
                onToggleZen = { zenMode = !zenMode },
                drawerExpandedOverride = drawerExpandedOverride,
                onDrawerExpandedChange = { drawerExpandedOverride = it },
                stewardOpen = stewardOpen,
                onToggleSteward = { stewardOpen = !stewardOpen },
                stewardPanel = { windowClass ->
                    EstateStewardDraftPanel(
                        selectedProject = selectedProject,
                        activeViewTitle = selectedDestination.label,
                        windowClass = windowClass,
                        onClose = { stewardOpen = false },
                    )
                },
            ) { navState ->
                when (selectedDestination.id) {
                    AgentInkDestinationId.Inbox.id -> InboxDraftView(
                        navState = navState,
                        decisions = decisions,
                        onConfirmDecision = { id, key ->
                            decisions = decisions.map { item ->
                                if (item.id == id) item.copy(confirmedKey = key) else item
                            }
                        },
                    )
                    AgentInkDestinationId.Board.id -> BoardDraftView(
                        navState = navState,
                        specs = specs,
                    )
                    AgentInkDestinationId.Missions.id -> MissionsDraftView(
                        navState = navState,
                        missions = missions,
                    )
                    AgentInkDestinationId.Orders.id -> OverviewDraftView(
                        destinationId = AgentInkDestinationId.Orders,
                        title = "Rozkazy i kolejka promptów",
                        subtitle = "Przygotowane rozkazy dla projektów i agentów",
                        highlights = listOf(
                            "Kolejka agentink (2)" to "1. Dopiąć testy breakpointów tabletu 7\"–13\" · 2. Podpiąć live GET /v1/status z KMP :shared",
                            "Szablony wypraw" to "spec-flow-lean · przegląd zmian · szybki fix z bramkami",
                        ),
                    )
                    AgentInkDestinationId.Village.id -> OverviewDraftView(
                        destinationId = AgentInkDestinationId.Village,
                        title = "Wioska projektu · $selectedProject",
                        subtitle = "Budynki, Garnizon i mapa modułów krytycznych",
                        highlights = listOf(
                            "Garnizon" to "Szybkie wysyłanie misji agentów z wyborem profilu i workflow.",
                            "Moduły krytyczne" to "internal/platform/eventlog — moduł oznaczony przez właściciela.",
                        ),
                    )
                    AgentInkDestinationId.World.id -> OverviewDraftView(
                        destinationId = AgentInkDestinationId.World,
                        title = "Mapa świata",
                        subtitle = "Wszystkie zarejestrowane osady projektów",
                        highlights = listOf(
                            "agentink" to "1 aktywna misja · $openInboxCount otwarte decyzje · INK-56 & INK-57",
                            "unbrainrot-app" to "Referencja wzorca tabletowego i e-ink (bez sprzężenia budowania)",
                            "aiwatcher" to "Aktywne specy badawcze i weryfikacyjne",
                        ),
                    )
                    AgentInkDestinationId.Scout.id -> OverviewDraftView(
                        destinationId = AgentInkDestinationId.Scout,
                        title = "Wyprawy zwiadowcze",
                        subtitle = "Aktywne badania i raporty z piaskownicy",
                        highlights = listOf(
                            "Zwiad #1 · Encodery PL" to "Porównanie małych modeli pod zadania lokalne (INK-46 / INK-47).",
                        ),
                    )
                    AgentInkDestinationId.Knowledge.id -> OverviewDraftView(
                        destinationId = AgentInkDestinationId.Knowledge,
                        title = "Graf wiedzy i pamięć decyzji",
                        subtitle = "Powiązane ADR-y, specy i utrwalone wzorce",
                        highlights = listOf(
                            "ADR 0059 & ADR 0060" to "Fundament KMP/Android/iOS oraz tablet-only shell (≥7\" / sw600dp+).",
                            "Leśny zielnik (DESIGN.md)" to "Spójna paleta, kroje Vollkorn + Nunito i reguły płaskiego e-ink.",
                        ),
                    )
                    AgentInkDestinationId.Plans.id -> OverviewDraftView(
                        destinationId = AgentInkDestinationId.Plans,
                        title = "Plany bazowe",
                        subtitle = "Kolejki speców w docs/plans/",
                        highlights = listOf(
                            "Mobile Tablet Client" to "INK-56 (fundament KMP) → INK-57 (draft menu ≥7\") → live sync z inkd",
                        ),
                    )
                    AgentInkDestinationId.Settings.id -> SettingsDraftView(
                        navState = navState,
                        appearance = appearance,
                        onAppearanceChange = { appearance = it },
                        dockSide = dockSide,
                        onDockSideChange = { dockSide = it },
                        drawerOverride = drawerExpandedOverride,
                        onDrawerOverrideChange = { drawerExpandedOverride = it },
                        hubBaseUrl = hubBaseUrl,
                        profile = profile,
                    )
                }
            }
        }
    }
}

private tailrec fun Context.findActivity(): Activity? = when (this) {
    is Activity -> this
    is ContextWrapper -> baseContext.findActivity()
    else -> null
}
