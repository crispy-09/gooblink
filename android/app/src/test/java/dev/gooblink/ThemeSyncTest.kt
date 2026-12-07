package dev.gooblink

import dev.goob.kit.SharedColour
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config

/** The computer's `theme` message: kept for the screens and on disk, cleared by "no seed" and by forgetting. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class ThemeSyncTest {
    private fun stored() = Store(RuntimeEnvironment.getApplication()).computerColour

    @Test
    fun keptAndCleared() {
        // App.onCreate has run Bridge.init.
        Bridge.themeFromComputer("#2E7D4F", false)
        val green = SharedColour(0xFF2E7D4F.toInt(), false)
        assertEquals(green, Bridge.computerColour)
        assertEquals(green, stored()) // there before the link is up next time

        Bridge.themeFromComputer("#2e7d4f", true)
        assertEquals(true, stored()!!.tint)

        Bridge.themeFromComputer("not a colour", true)
        assertNull(Bridge.computerColour)
        assertNull(stored())

        Bridge.themeFromComputer("#3a6ea5", true)
        Bridge.forgetMac()
        assertNull(Bridge.computerColour)
        assertNull(stored())
    }
}
