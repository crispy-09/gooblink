// GoobKit tokens for the Android apps (Jetpack Compose): the same colours, type, spacing and radii as
// ui/src/tokens.css, so the phone apps match the desktop ones. Change both together; `npm test` in ui/ compares
// the colours here with tokens.css and fails if they drift.
//
// Copy this file into the app (package name to suit), then wrap the UI in GoobTheme { … }. Read values through
// GoobTheme.colors / GoobTheme.spacing etc. CSS px map to dp, and font px map to sp.
//
// GoobLink's copy, changed in a few places only: LocalGoobColors is internal; GoobTheme(colors) takes finished
// colours, so SuiteTheme.kt can lay a palette made from a seed over them; and two framed-window values the kit's
// copy doesn't have yet, `cardBorder` (tokens.css --card-border) and `GoobRadii.card` (--radius-card).

package dev.goob.kit

import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.darkColorScheme
import androidx.compose.material3.lightColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.lerp
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp

/** The accent palette. Each app picks one (GoobMessages blue, GoobLink teal, …). */
enum class GoobAccent { Blue, Teal, Green, Indigo, Purple, Pink, Orange }

@Immutable
data class GoobColors(
    val accent: Color,
    val accentText: Color,
    val onAccent: Color,
    val bg: Color,
    val surface: Color,
    val raised: Color,
    val separator: Color,
    val fill: Color,
    val hover: Color,
    val pressed: Color,
    val text: Color,
    val text2: Color,
    val text3: Color,
    val placeholder: Color,
    val switchOff: Color,
    val field: Color,
    val fieldBorder: Color,
    val notice: Color,
    val onNotice: Color,
    val errorBg: Color,
    val onError: Color,
    val danger: Color,
    val dangerText: Color,
    val onDanger: Color,
    val success: Color,
    val isDark: Boolean,
) {
    // The framed window's colours (tokens.css --frame, --card, --card-group): made from the grounds above, as on the
    // desktop, so a seeded palette moves them too. The frame is the window's ground, the card a step lighter.
    val frame: Color get() = surface
    val card: Color get() = if (isDark) raised else bg
    val cardGroup: Color get() = surface
    /** --card-border: --separator in light; in dark color-mix(in srgb, --separator 70%, --text 8%) (78% opaque). */
    val cardBorder: Color get() = if (isDark) lerp(separator, text, 8f / 78f).copy(alpha = 0.78f) else separator
}

object GoobPalette {
    // tokens: palette-light
    val BlueLight = Color(0xFF006FF0)
    val TealLight = Color(0xFF0D8090)
    val GreenLight = Color(0xFF19864A)
    val IndigoLight = Color(0xFF5856D6)
    val PurpleLight = Color(0xFF9B3FD0)
    val PinkLight = Color(0xFFD92C5F)
    val OrangeLight = Color(0xFFBA5900)
    val RedLight = Color(0xFFE3231C)
    val GrayLight = Color(0xFF8A8A8F)
    // the same hues as text on the window's backgrounds (at least 4.5:1)
    val BlueTextLight = Color(0xFF0062D5)
    val TealTextLight = Color(0xFF0B7280)
    val GreenTextLight = Color(0xFF167641)
    val IndigoTextLight = Color(0xFF5856D6)
    val PurpleTextLight = Color(0xFF9636CE)
    val PinkTextLight = Color(0xFFC42353)
    val OrangeTextLight = Color(0xFFA54F00)
    val RedTextLight = Color(0xFFCA1F19)

    // tokens: palette-dark
    val BlueDark = Color(0xFF006FF0)
    val TealDark = Color(0xFF12828A)
    val GreenDark = Color(0xFF24854E)
    val IndigoDark = Color(0xFF6663EF)
    val PurpleDark = Color(0xFFA743E4)
    val PinkDark = Color(0xFFDD2664)
    val OrangeDark = Color(0xFFB95A07)
    val RedDark = Color(0xFFEA0D00)
    val GrayDark = Color(0xFF6E6E73)
    // the same hues as text on the window's backgrounds (at least 4.5:1)
    val BlueTextDark = Color(0xFF58A6FF)
    val TealTextDark = Color(0xFF19B4C0)
    val GreenTextDark = Color(0xFF32BA6D)
    val IndigoTextDark = Color(0xFF9B9AF5)
    val PurpleTextDark = Color(0xFFC88AEF)
    val PinkTextDark = Color(0xFFEC82A5)
    val OrangeTextDark = Color(0xFFF68521)
    val RedTextDark = Color(0xFFFF7B74)

    /** The accent as a fill (buttons, selected rows, switches): white on it is at least 4.5:1. */
    fun accent(a: GoobAccent, dark: Boolean): Color = when (a) {
        GoobAccent.Blue -> if (dark) BlueDark else BlueLight
        GoobAccent.Teal -> if (dark) TealDark else TealLight
        GoobAccent.Green -> if (dark) GreenDark else GreenLight
        GoobAccent.Indigo -> if (dark) IndigoDark else IndigoLight
        GoobAccent.Purple -> if (dark) PurpleDark else PurpleLight
        GoobAccent.Pink -> if (dark) PinkDark else PinkLight
        GoobAccent.Orange -> if (dark) OrangeDark else OrangeLight
    }

    /** The accent as text or thin icons on the window's backgrounds. */
    fun accentText(a: GoobAccent, dark: Boolean): Color = when (a) {
        GoobAccent.Blue -> if (dark) BlueTextDark else BlueTextLight
        GoobAccent.Teal -> if (dark) TealTextDark else TealTextLight
        GoobAccent.Green -> if (dark) GreenTextDark else GreenTextLight
        GoobAccent.Indigo -> if (dark) IndigoTextDark else IndigoTextLight
        GoobAccent.Purple -> if (dark) PurpleTextDark else PurpleTextLight
        GoobAccent.Pink -> if (dark) PinkTextDark else PinkTextLight
        GoobAccent.Orange -> if (dark) OrangeTextDark else OrangeTextLight
    }
}

fun goobLightColors(accent: GoobAccent = GoobAccent.Blue) = GoobColors(
    accent = GoobPalette.accent(accent, dark = false),
    accentText = GoobPalette.accentText(accent, dark = false),
    onAccent = Color(0xFFFFFFFF),
    // tokens: light
    bg = Color(0xFFFFFFFF),
    surface = Color(0xFFF2F2F4),
    raised = Color(0xFFFFFFFF),
    separator = Color(0xFFDEDEE2),
    fill = Color(0xFFE9E9EB),
    hover = Color(0x0B000000),   // rgba(0, 0, 0, 0.045)
    pressed = Color(0x17000000), // rgba(0, 0, 0, 0.09)
    text = Color(0xFF1C1C1E),
    text2 = Color(0xFF646469),
    text3 = Color(0xFFA1A1A6),
    placeholder = Color(0xFF67676C),
    switchOff = Color(0xFF8A8A8E),
    field = Color(0xFFFFFFFF),
    fieldBorder = Color(0xFFD1D1D6),
    notice = Color(0xFFFFF4D6),
    onNotice = Color(0xFF6B4E00),
    errorBg = Color(0xFFFFE5E3),
    onError = Color(0xFF9F1D17),
    // end tokens
    danger = GoobPalette.RedLight,
    dangerText = GoobPalette.RedTextLight,
    onDanger = Color(0xFFFFFFFF),
    success = GoobPalette.GreenLight,
    isDark = false,
)

fun goobDarkColors(accent: GoobAccent = GoobAccent.Blue) = GoobColors(
    accent = GoobPalette.accent(accent, dark = true),
    accentText = GoobPalette.accentText(accent, dark = true),
    onAccent = Color(0xFFFFFFFF),
    // tokens: dark
    bg = Color(0xFF1E1E1E),
    surface = Color(0xFF262628),
    raised = Color(0xFF2C2C2E),
    separator = Color(0xFF38383A),
    fill = Color(0xFF3B3B3D),
    hover = Color(0x0FFFFFFF),   // rgba(255, 255, 255, 0.06)
    pressed = Color(0x1CFFFFFF), // rgba(255, 255, 255, 0.11)
    text = Color(0xFFF5F5F7),
    text2 = Color(0xFFAAAAAF),
    text3 = Color(0xFF6E6E73),
    placeholder = Color(0xFFA3A3A7),
    switchOff = Color(0xFF76767A),
    field = Color(0xFF2C2C2E),
    fieldBorder = Color(0xFF48484A),
    notice = Color(0xFF3A3000),
    onNotice = Color(0xFFFFD76A),
    errorBg = Color(0xFF3D1614),
    onError = Color(0xFFFF9D97),
    // end tokens
    danger = GoobPalette.RedDark,
    dangerText = GoobPalette.RedTextDark,
    onDanger = Color(0xFFFFFFFF),
    success = GoobPalette.GreenDark,
    isDark = true,
)

/** Spacing: a 4dp grid with 2dp and 6dp for tight spots (CSS --space-1 … --space-8). */
object GoobSpacing {
    val s1 = 2.dp
    val s2 = 4.dp
    val s3 = 6.dp
    val s4 = 8.dp
    val s5 = 12.dp
    val s6 = 16.dp
    val s7 = 24.dp
    val s8 = 32.dp
}

/** Corner radii (CSS --radius-*). */
object GoobRadii {
    val xs = RoundedCornerShape(4.dp)
    val sm = RoundedCornerShape(6.dp)
    val md = RoundedCornerShape(8.dp)
    val lg = RoundedCornerShape(10.dp)
    val xl = RoundedCornerShape(14.dp)
    /** --radius-card: the framed window's content card (the same 14 as xl, named for what it is). */
    val card = RoundedCornerShape(14.dp)
    val bubble = RoundedCornerShape(18.dp)
    val full = RoundedCornerShape(percent = 50)
}

/** Type scale (CSS --text-*). The system font (Roboto) stands in for the desktop's system UI font. */
object GoobType {
    val xs = TextStyle(fontSize = 11.sp, lineHeight = 14.sp)
    val sm = TextStyle(fontSize = 12.sp, lineHeight = 15.sp)
    val md = TextStyle(fontSize = 13.sp, lineHeight = 17.sp)
    val base = TextStyle(fontSize = 14.sp, lineHeight = 20.sp)
    val lg = TextStyle(fontSize = 15.sp, lineHeight = 21.sp)
    val xl = TextStyle(fontSize = 17.sp, lineHeight = 22.sp, fontWeight = FontWeight.SemiBold)
    val xxl = TextStyle(fontSize = 21.sp, lineHeight = 26.sp, fontWeight = FontWeight.SemiBold)
    val groupTitle = sm.copy(fontWeight = FontWeight.SemiBold)
}

/** Motion durations in milliseconds (CSS --duration-*). */
object GoobMotion {
    const val FAST = 120
    const val NORMAL = 180
    const val SLOW = 300
}

internal val LocalGoobColors = staticCompositionLocalOf { goobLightColors() }

object GoobTheme {
    val colors: GoobColors @Composable get() = LocalGoobColors.current
    val spacing = GoobSpacing
    val radii = GoobRadii
    val type = GoobType
}

/**
 * Wraps the app in the Goob colours. Also sets a matching Material 3 colour scheme, so stock Material components
 * (dialogs, text fields) pick up the accent and surfaces without restyling.
 */
@Composable
fun GoobTheme(accent: GoobAccent, dark: Boolean = isSystemInDarkTheme(), content: @Composable () -> Unit) =
    GoobTheme(if (dark) goobDarkColors(accent) else goobLightColors(accent), content)

/** The same with finished colours (a palette made from a seed laid over the fixed ones). */
@Composable
fun GoobTheme(c: GoobColors, content: @Composable () -> Unit) {
    val material = if (c.isDark) {
        darkColorScheme(
            primary = c.accent, onPrimary = c.onAccent, background = c.bg, onBackground = c.text,
            surface = c.bg, onSurface = c.text, surfaceVariant = c.surface, onSurfaceVariant = c.text2,
            outline = c.fieldBorder, outlineVariant = c.separator, error = c.danger, onError = c.onDanger,
            surfaceContainer = c.raised, surfaceContainerHigh = c.raised, surfaceContainerHighest = c.fill,
        )
    } else {
        lightColorScheme(
            primary = c.accent, onPrimary = c.onAccent, background = c.bg, onBackground = c.text,
            surface = c.bg, onSurface = c.text, surfaceVariant = c.surface, onSurfaceVariant = c.text2,
            outline = c.fieldBorder, outlineVariant = c.separator, error = c.danger, onError = c.onDanger,
            surfaceContainer = c.raised, surfaceContainerHigh = c.raised, surfaceContainerHighest = c.fill,
        )
    }
    CompositionLocalProvider(LocalGoobColors provides c) {
        MaterialTheme(colorScheme = material, content = content)
    }
}
