// The suite theme on the phone (GoobKit's contracts/theme.md, and android/README.md there): light or dark, and the
// colour, turned into GoobKit's colours with the same paletteFromSeed as the desktop apps. The phone can't read the
// computer's theme file; its "from the wallpaper" is the colour Android itself took from the phone's wallpaper (or
// the one picked in Wallpaper & style), so phone and computer match when their pictures do.

package dev.goob.kit

import android.content.Context
import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalContext

enum class Appearance { System, Light, Dark }

/** Where the colour comes from: Android's wallpaper colour, one colour picked here, or the app's own accent. */
enum class ColourSource { Wallpaper, Custom, App }

data class ThemeChoice(
    val appearance: Appearance = Appearance.System,
    val source: ColourSource = ColourSource.Wallpaper,
    val custom: Int = SuiteColours.presets[0].second,
    val tint: Boolean = true,
)

object SuiteColours {
    /** GoobKit's preset colours (ui/src/lib/suitetheme.svelte.js, presetColours), with their names. */
    val presets: List<Pair<String, Int>> = listOf(
        "Blue" to 0xFF3A6EA5.toInt(), "Teal" to 0xFF0D8090.toInt(), "Green" to 0xFF2E7D4F.toInt(),
        "Indigo" to 0xFF5856D6.toInt(), "Purple" to 0xFF9B3FD0.toInt(), "Pink" to 0xFFC2185B.toInt(),
        "Orange" to 0xFFD0451B.toInt(), "Gold" to 0xFFB07D12.toInt(), "Graphite" to 0xFF6B7280.toInt(),
    )

    /** Android's own seed-derived accent (Material You, Android 12+): the wallpaper's colour, or the one picked. */
    fun wallpaperSeed(ctx: Context): Int? = try {
        ctx.getColor(android.R.color.system_accent1_500)
    } catch (e: Exception) { null }

    /** GoobKit's colours for a choice: the fixed tokens, with the palette made from the seed laid over them. */
    fun colors(choice: ThemeChoice, dark: Boolean, wallpaper: Int?, appAccent: GoobAccent): GoobColors {
        val base = if (dark) goobDarkColors(appAccent) else goobLightColors(appAccent)
        val seed = when (choice.source) {
            ColourSource.Wallpaper -> wallpaper
            ColourSource.Custom -> choice.custom
            ColourSource.App -> null
        } ?: return base
        val p = PaletteFromSeed.of(seed, choice.tint)
        val r = if (dark) p.dark else p.light
        return base.copy(
            accent = Color(r.accent), accentText = Color(r.accentText), bg = Color(r.bg), surface = Color(r.surface),
            raised = Color(r.raised), separator = Color(r.separator), fill = Color(r.fill), field = Color(r.field),
        )
    }
}

/** The choice, kept in the app's own preferences (the phone has no shared theme file). */
class ThemeStore(ctx: Context) {
    private val p = ctx.getSharedPreferences("appearance", Context.MODE_PRIVATE)

    var choice by mutableStateOf(read())
        private set

    private fun read() = ThemeChoice(
        appearance = runCatching { Appearance.valueOf(p.getString("appearance", null)!!) }.getOrDefault(Appearance.System),
        source = runCatching { ColourSource.valueOf(p.getString("source", null)!!) }.getOrDefault(ColourSource.Wallpaper),
        custom = p.getInt("custom", SuiteColours.presets[0].second),
        tint = p.getBoolean("tint", true),
    )

    fun update(f: (ThemeChoice) -> ThemeChoice) {
        val c = f(choice)
        choice = c
        p.edit().putString("appearance", c.appearance.name).putString("source", c.source.name)
            .putInt("custom", c.custom).putBoolean("tint", c.tint).apply()
    }
}

/** Wraps the UI in the suite's colours for `choice`; `appAccent` is the app's own (GoobLink: teal). */
@Composable
fun GoobSuiteTheme(choice: ThemeChoice, appAccent: GoobAccent, content: @Composable () -> Unit) {
    val ctx = LocalContext.current
    val dark = when (choice.appearance) {
        Appearance.System -> isSystemInDarkTheme()
        Appearance.Light -> false
        Appearance.Dark -> true
    }
    val wallpaper = remember(LocalConfiguration.current) { SuiteColours.wallpaperSeed(ctx) }
    val colors = remember(choice, dark, wallpaper, appAccent) { SuiteColours.colors(choice, dark, wallpaper, appAccent) }
    GoobTheme(colors, content)
}
