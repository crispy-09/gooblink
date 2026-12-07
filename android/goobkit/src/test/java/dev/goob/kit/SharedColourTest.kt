package dev.goob.kit

import androidx.compose.ui.graphics.Color
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

/** The computer's colour (SharedColour) and how it wins over the phone's own choice. */
class SharedColourTest {
    private val pink = SharedColour(0xFFC2185B.toInt(), tint = false)

    @Test
    fun parses() {
        assertEquals(pink, SharedColour.parse("#C2185B", false))
        assertEquals("#c2185b", SharedColour.parse("#c2185b", true)!!.hex)
        assertNull(SharedColour.parse("", true))
        assertNull(SharedColour.parse(null, true))
        assertNull(SharedColour.parse("#c2185", true))
        assertNull(SharedColour.parse("c2185b0", true))
        assertNull(SharedColour.parse("#gggggg", true))
    }

    private fun colours(choice: ThemeChoice, shared: SharedColour?, dark: Boolean = false) =
        SuiteColours.colors(choice, dark, wallpaper = null, appAccent = GoobAccent.Teal, shared = shared)

    @Test
    fun sharedColourWins() {
        val own = ThemeChoice(source = ColourSource.Custom, custom = SuiteColours.presets[0].second, tint = true)
        for (dark in listOf(false, true)) {
            val p = PaletteFromSeed.of(pink.seed, pink.tint).let { if (dark) it.dark else it.light }
            val c = colours(own, pink, dark)
            assertEquals(Color(p.accent), c.accent)
            assertEquals(Color(p.accentText), c.accentText)
            assertEquals(Color(p.bg), c.bg) // untinted: the computer's tint, not the phone's
            assertEquals(dark, c.isDark)  // light and dark stay the phone's
        }
    }

    @Test
    fun ownChoiceWhenOffOrNeverReceived() {
        val own = ThemeChoice(source = ColourSource.Custom, custom = SuiteColours.presets[0].second)
        assertEquals(colours(own, null), colours(own.copy(matchShared = false), pink))
        val app = ThemeChoice(source = ColourSource.App)
        assertEquals(goobLightColors(GoobAccent.Teal), colours(app, null))
        // "GoobLink's own" on the phone still follows the computer while matching.
        assertEquals(Color(PaletteFromSeed.of(pink.seed, false).light.accent), colours(app, pink).accent)
    }
}
