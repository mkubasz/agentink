package dev.agentink.mobile.ui.components

import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.ColorScheme
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Shapes
import androidx.compose.material3.Typography
import androidx.compose.material3.darkColorScheme
import androidx.compose.material3.lightColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ColorFilter
import androidx.compose.ui.graphics.ColorMatrix
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.Font
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontVariation
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp

/**
 * Color tokens of `DESIGN.md` ("Leśny zielnik"). Values come from the generated [AgentInkTokens]
 * (`just tokens`, INK-64); only `Accent` and `ReaderDesk` have no token in `00-tokens.css` and stay here.
 */
object AgentInkPalette {
    val Primary = Color(AgentInkTokens.Light.Primary)
    val PrimaryForeground = Color(AgentInkTokens.Light.PrimaryFg)
    val Secondary = Color(AgentInkTokens.Light.Secondary)
    val SecondaryForeground = Color(AgentInkTokens.Light.SecondaryFg)
    val Agent = Color(AgentInkTokens.Light.Agent)
    val AgentSoft = Color(AgentInkTokens.Light.AgentSoft)
    val Attention = Color(AgentInkTokens.Light.Attention)
    val AttentionBorder = Color(AgentInkTokens.Light.AttentionBorder)
    val Destructive = Color(AgentInkTokens.Light.Destructive)
    val DestructiveForeground = Color(AgentInkTokens.Light.DestructiveFg)
    val Warning = Color(AgentInkTokens.Light.Warning)
    val Game = Color(AgentInkTokens.Light.Gold)
    val GameStrong = Color(AgentInkTokens.Light.GoldDeep)
    val Background = Color(AgentInkTokens.Light.Bg)
    val Foreground = Color(AgentInkTokens.Light.Fg)
    val Card = Color(AgentInkTokens.Light.Card)
    val CardRim = Color(AgentInkTokens.Light.CardRim)
    val Muted = Color(AgentInkTokens.Light.Muted)
    val MutedForeground = Color(AgentInkTokens.Light.MutedFg)
    val Accent = Color(0xFFDECFA6)
    val Border = Color(AgentInkTokens.Light.Border)
    val Input = Color(AgentInkTokens.Light.Input)
    val ReaderDesk = Color(0xFFE2D6B8)

    // Evening Dark tokens (DESIGN.md — opt-in, never auto-switched)
    val NightPrimary = Color(AgentInkTokens.Dark.Primary)
    val NightPrimaryForeground = Color(AgentInkTokens.Dark.PrimaryFg)
    val NightSecondary = Color(AgentInkTokens.Dark.Secondary)
    val NightSecondaryForeground = Color(AgentInkTokens.Dark.SecondaryFg)
    val NightAgent = Color(AgentInkTokens.Dark.Agent)
    val NightAgentSoft = Color(AgentInkTokens.Dark.AgentSoft)
    val NightAttention = Color(AgentInkTokens.Dark.Attention)
    val NightAttentionBorder = Color(AgentInkTokens.Dark.AttentionBorder)
    val NightDestructive = Color(AgentInkTokens.Dark.Destructive)
    val NightDestructiveForeground = Color(AgentInkTokens.Dark.DestructiveFg)
    val NightBackground = Color(AgentInkTokens.Dark.Bg)
    val NightForeground = Color(AgentInkTokens.Dark.Fg)
    val NightCard = Color(AgentInkTokens.Dark.Card)
    val NightCardRim = Color(AgentInkTokens.Dark.CardRim)
    val NightMuted = Color(AgentInkTokens.Dark.Muted)
    val NightMutedForeground = Color(AgentInkTokens.Dark.MutedFg)
    val NightBorder = Color(AgentInkTokens.Dark.Border)
    val NightInput = Color(AgentInkTokens.Dark.Input)
}

enum class AgentInkAppearance {
    Light,
    Night,
    EInkMonochrome,
}

@Immutable
data class AgentInkExtendedColors(
    val agent: Color,
    val agentSoft: Color,
    val attention: Color,
    val attentionBorder: Color,
    val game: Color,
    val gameStrong: Color,
    val cardRim: Color,
    val rule: Color,
    val isMonochrome: Boolean,
)

private val LightExtendedColors = AgentInkExtendedColors(
    agent = AgentInkPalette.Agent,
    agentSoft = AgentInkPalette.AgentSoft,
    attention = AgentInkPalette.Attention,
    attentionBorder = AgentInkPalette.AttentionBorder,
    game = AgentInkPalette.Game,
    gameStrong = AgentInkPalette.GameStrong,
    cardRim = AgentInkPalette.CardRim,
    rule = AgentInkPalette.Input.copy(alpha = 0.60f),
    isMonochrome = false,
)

private val NightExtendedColors = AgentInkExtendedColors(
    agent = AgentInkPalette.NightAgent,
    agentSoft = AgentInkPalette.NightAgentSoft,
    attention = AgentInkPalette.NightAttention,
    attentionBorder = AgentInkPalette.NightAttentionBorder,
    game = Color(0xFFEAB954),
    gameStrong = Color(0xFFF4CC76),
    cardRim = AgentInkPalette.NightCardRim,
    rule = AgentInkPalette.NightInput.copy(alpha = 0.55f),
    isMonochrome = false,
)

private val EInkExtendedColors = AgentInkExtendedColors(
    agent = Color(0xFF1A1A1A),
    agentSoft = Color(0xFFEFEFEF),
    attention = Color(0xFFF2F2F2),
    attentionBorder = Color(0xFF222222),
    game = Color(0xFFE0E0E0),
    gameStrong = Color(0xFF111111),
    cardRim = Color.White,
    rule = Color(0xFF555555),
    isMonochrome = true,
)

val LocalAgentInkColors = staticCompositionLocalOf { LightExtendedColors }
val LocalAgentInkAppearance = staticCompositionLocalOf { AgentInkAppearance.Light }
internal val LocalIllustrationFilter = staticCompositionLocalOf<ColorFilter?> { null }

private val GrayscaleFilter = ColorFilter.colorMatrix(ColorMatrix().apply { setToSaturation(0f) })

private val LightParchmentScheme: ColorScheme = lightColorScheme(
    primary = AgentInkPalette.Primary,
    onPrimary = AgentInkPalette.PrimaryForeground,
    secondary = AgentInkPalette.Secondary,
    onSecondary = AgentInkPalette.SecondaryForeground,
    secondaryContainer = AgentInkPalette.Secondary,
    onSecondaryContainer = AgentInkPalette.SecondaryForeground,
    tertiary = AgentInkPalette.Agent,
    onTertiary = Color.White,
    tertiaryContainer = AgentInkPalette.AgentSoft,
    onTertiaryContainer = AgentInkPalette.Foreground,
    background = AgentInkPalette.Background,
    onBackground = AgentInkPalette.Foreground,
    surface = AgentInkPalette.Background,
    onSurface = AgentInkPalette.Foreground,
    surfaceVariant = AgentInkPalette.Muted,
    onSurfaceVariant = AgentInkPalette.MutedForeground,
    surfaceContainer = AgentInkPalette.Card,
    surfaceContainerLow = AgentInkPalette.CardRim,
    surfaceContainerHigh = AgentInkPalette.Accent,
    outline = AgentInkPalette.Input,
    outlineVariant = AgentInkPalette.Border,
    error = AgentInkPalette.Destructive,
    onError = AgentInkPalette.DestructiveForeground,
)

private val NightParchmentScheme: ColorScheme = darkColorScheme(
    primary = AgentInkPalette.NightPrimary,
    onPrimary = AgentInkPalette.NightPrimaryForeground,
    secondary = AgentInkPalette.NightSecondary,
    onSecondary = AgentInkPalette.NightSecondaryForeground,
    secondaryContainer = Color(0xFF425232),
    onSecondaryContainer = AgentInkPalette.NightForeground,
    tertiary = AgentInkPalette.NightAgent,
    onTertiary = Color(0xFF1B142C),
    tertiaryContainer = AgentInkPalette.NightAgentSoft,
    onTertiaryContainer = AgentInkPalette.NightForeground,
    background = AgentInkPalette.NightBackground,
    onBackground = AgentInkPalette.NightForeground,
    surface = AgentInkPalette.NightBackground,
    onSurface = AgentInkPalette.NightForeground,
    surfaceVariant = AgentInkPalette.NightMuted,
    onSurfaceVariant = AgentInkPalette.NightMutedForeground,
    surfaceContainer = AgentInkPalette.NightCard,
    surfaceContainerLow = AgentInkPalette.NightCardRim,
    surfaceContainerHigh = Color(0xFF3B3F2C),
    outline = AgentInkPalette.NightInput,
    outlineVariant = AgentInkPalette.NightBorder,
    error = AgentInkPalette.NightDestructive,
    onError = AgentInkPalette.NightDestructiveForeground,
)

private val EInkMonochromeScheme: ColorScheme = lightColorScheme(
    primary = Color.Black,
    onPrimary = Color.White,
    secondary = Color(0xFFD8D8D8),
    onSecondary = Color.Black,
    secondaryContainer = Color(0xFFDADADA),
    onSecondaryContainer = Color.Black,
    tertiary = Color(0xFF1F1F1F),
    onTertiary = Color.White,
    tertiaryContainer = Color(0xFFEDEDED),
    onTertiaryContainer = Color.Black,
    background = Color.White,
    onBackground = Color.Black,
    surface = Color.White,
    onSurface = Color.Black,
    surfaceVariant = Color(0xFFEDEDED),
    onSurfaceVariant = Color(0xFF2B2B2B),
    surfaceContainer = Color(0xFFF4F4F4),
    surfaceContainerLow = Color.White,
    surfaceContainerHigh = Color(0xFFE5E5E5),
    outline = Color(0xFF222222),
    outlineVariant = Color(0xFF666666),
    error = Color(0xFF1A1A1A),
    onError = Color.White,
)

private val VollkornFontFamily = FontFamily(
    Font(
        resId = R.font.vollkorn,
        weight = FontWeight.Bold,
        variationSettings = FontVariation.Settings(FontVariation.weight(700)),
    ),
)

private val NunitoFontFamily = FontFamily(
    Font(
        resId = R.font.nunito,
        weight = FontWeight.Normal,
        variationSettings = FontVariation.Settings(FontVariation.weight(400)),
    ),
    Font(
        resId = R.font.nunito,
        weight = FontWeight.Bold,
        variationSettings = FontVariation.Settings(FontVariation.weight(700)),
    ),
)

val AgentInkTypography = Typography(
    displaySmall = TextStyle(
        fontFamily = VollkornFontFamily,
        fontWeight = FontWeight.Bold,
        fontSize = 28.sp,
        lineHeight = 34.sp,
    ),
    headlineMedium = TextStyle(
        fontFamily = VollkornFontFamily,
        fontWeight = FontWeight.Bold,
        fontSize = 22.sp,
        lineHeight = 28.sp,
    ),
    headlineSmall = TextStyle(
        fontFamily = VollkornFontFamily,
        fontWeight = FontWeight.Bold,
        fontSize = 19.sp,
        lineHeight = 25.sp,
    ),
    titleLarge = TextStyle(
        fontFamily = VollkornFontFamily,
        fontWeight = FontWeight.Bold,
        fontSize = 17.sp,
        lineHeight = 23.sp,
    ),
    titleMedium = TextStyle(
        fontFamily = VollkornFontFamily,
        fontWeight = FontWeight.Bold,
        fontSize = 15.sp,
        lineHeight = 20.sp,
    ),
    bodyLarge = TextStyle(
        fontFamily = NunitoFontFamily,
        fontWeight = FontWeight.Normal,
        fontSize = 15.sp,
        lineHeight = 22.sp,
        fontFeatureSettings = "lnum",
    ),
    bodyMedium = TextStyle(
        fontFamily = NunitoFontFamily,
        fontWeight = FontWeight.Normal,
        fontSize = 14.sp,
        lineHeight = 20.sp,
        fontFeatureSettings = "lnum",
    ),
    bodySmall = TextStyle(
        fontFamily = NunitoFontFamily,
        fontWeight = FontWeight.Normal,
        fontSize = 12.sp,
        lineHeight = 17.sp,
        fontFeatureSettings = "lnum",
    ),
    labelLarge = TextStyle(
        fontFamily = NunitoFontFamily,
        fontWeight = FontWeight.Bold,
        fontSize = 14.sp,
        lineHeight = 18.sp,
        fontFeatureSettings = "lnum",
    ),
    labelMedium = TextStyle(
        fontFamily = NunitoFontFamily,
        fontWeight = FontWeight.Bold,
        fontSize = 12.sp,
        lineHeight = 16.sp,
        fontFeatureSettings = "lnum",
    ),
    labelSmall = TextStyle(
        fontFamily = NunitoFontFamily,
        fontWeight = FontWeight.Bold,
        fontSize = 11.sp,
        lineHeight = 14.sp,
        fontFeatureSettings = "lnum",
    ),
)

val AgentInkShapes = Shapes(
    extraSmall = RoundedCornerShape(4.dp),
    small = RoundedCornerShape(8.dp),
    medium = RoundedCornerShape(10.dp),
    large = RoundedCornerShape(14.dp),
)

fun colorSchemeForAppearance(appearance: AgentInkAppearance): ColorScheme = when (appearance) {
    AgentInkAppearance.Light -> LightParchmentScheme
    AgentInkAppearance.Night -> NightParchmentScheme
    AgentInkAppearance.EInkMonochrome -> EInkMonochromeScheme
}

@Composable
fun AgentInkTheme(
    appearance: AgentInkAppearance = AgentInkAppearance.Light,
    content: @Composable () -> Unit,
) {
    val extended = when (appearance) {
        AgentInkAppearance.Light -> LightExtendedColors
        AgentInkAppearance.Night -> NightExtendedColors
        AgentInkAppearance.EInkMonochrome -> EInkExtendedColors
    }
    val filter = if (appearance == AgentInkAppearance.EInkMonochrome) GrayscaleFilter else null
    CompositionLocalProvider(
        LocalAgentInkAppearance provides appearance,
        LocalAgentInkColors provides extended,
        LocalIllustrationFilter provides filter,
    ) {
        MaterialTheme(
            colorScheme = colorSchemeForAppearance(appearance),
            typography = AgentInkTypography,
            shapes = AgentInkShapes,
            content = content,
        )
    }
}
