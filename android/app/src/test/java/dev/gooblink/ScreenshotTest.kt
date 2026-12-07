package dev.gooblink

import android.graphics.Bitmap
import androidx.compose.runtime.Composable
import androidx.compose.ui.graphics.asAndroidBitmap
import androidx.compose.ui.test.captureToImage
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onRoot
import dev.goob.kit.Appearance
import dev.goob.kit.ColourSource
import dev.goob.kit.GoobAccent
import dev.goob.kit.GoobSuiteTheme
import dev.goob.kit.SharedColour
import dev.goob.kit.SuiteColours
import dev.goob.kit.ThemeChoice
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.ParameterizedRobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode
import java.io.File

/**
 * Draws every screen with made-up state, light and dark, into app/build/screenshots (or -Dscreenshots=<folder>),
 * so the look can be checked without a phone. Nothing here talks to Bridge or Bluetooth.
 */
@RunWith(ParameterizedRobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [36], qualifiers = "w411dp-h1300dp-xhdpi")
class ScreenshotTest(private val appearance: Appearance) {
    companion object {
        @JvmStatic @ParameterizedRobolectricTestRunner.Parameters(name = "{0}")
        fun appearances() = listOf(arrayOf<Any>(Appearance.Light), arrayOf<Any>(Appearance.Dark))
    }

    @get:Rule val rule = createComposeRule()

    private val out = File(System.getProperty("screenshots") ?: "build/screenshots").apply { mkdirs() }
    private val a = object : Actions {}
    private val back = {}

    private val connected = UiState(
        paired = true, linkUp = true, ready = true, macName = "Computer", macBattery = 82, macCharging = true,
        macMedia = MacMediaState(title = "A Song Title", artist = "An Artist", app = "GoobMusic", playing = true,
            sessions = listOf("a" to "GoobMusic", "b" to "Another player"), sel = ""),
    )
    private val away = UiState(paired = true, macName = "Computer", macSnap = "A Song Title · An Artist", macSeen = 1_700_000_000_000)
    private val fresh = UiState()
    private val pairing = UiState(pairing = true, pairCode = "123456")
    private val allowed = Perms(clipService = true, call = true, root = true)
    private val missing = Perms(listener = false, background = false, root = false)
    private val prefs = PhonePrefs(hasGlyph = true)

    private fun shot(name: String, choice: ThemeChoice, shared: SharedColour? = null, content: @Composable () -> Unit) {
        rule.setContent { GoobSuiteTheme(choice, GoobAccent.Teal, shared, content) }
        rule.waitForIdle()
        val bmp = rule.onRoot().captureToImage().asAndroidBitmap()
        File(out, "$name.png").outputStream().use { bmp.compress(Bitmap.CompressFormat.PNG, 100, it) }
    }

    private fun both(name: String, source: ColourSource = ColourSource.Custom, content: @Composable () -> Unit) {
        // A fixed seed (the suite's blue preset) for "custom", so the pictures don't depend on the test's wallpaper.
        val choice = ThemeChoice(appearance = appearance, source = source, custom = SuiteColours.presets[0].second)
        shot("$name-${appearance.name.lowercase()}", choice, content = content)
    }

    @Test fun home() = both("home-connected") { HomeScreen(connected, allowed, a) {} }
    @Test fun homeAway() = both("home-away") { HomeScreen(away, missing, a) {} }
    @Test fun homeFresh() = both("home-unpaired") { HomeScreen(fresh, Perms(bluetooth = false), a) {} }
    @Test fun general() = both("general") { GeneralPane(missing, a, back) }
    @Test fun notifications() = both("notifications") { NotificationsPane(missing, a, back) }
    @Test fun media() = both("media") { MediaPane(prefs, a, back) }
    @Test fun clipboard() = both("clipboard") { ClipboardPane(allowed, prefs, a, back) }
    @Test fun clipboardOff() = both("clipboard-no-service") { ClipboardPane(missing, prefs, a, back) }
    @Test fun focus() = both("focus") { FocusPane(allowed, a, back) }
    @Test fun continuity() = both("continuity") { ContinuityPane(connected, missing, a, back) }
    @Test fun files() = both("files") { FilesPane(missing, prefs, a, back) }
    @Test fun pairingCode() = both("pairing-code") { PairingPane(pairing, allowed, a, back) }
    @Test fun pairingPaired() = both("pairing-paired") { PairingPane(connected, allowed, a, back) }
    @Test fun appearance() = both("appearance") {
        AppearancePane(ThemeChoice(source = ColourSource.Custom, custom = SuiteColours.presets[0].second), null, connected, a, back)
    }

    // The computer's colour (its theme message): a made-up seed, the suite's green preset, untinted on the computer.
    // The phone's own choice is the blue preset, so a green accent shows the computer's colour won.
    private val computerGreen = SharedColour(SuiteColours.presets[2].second, tint = false)
    private fun synced(name: String, content: @Composable () -> Unit) {
        val choice = ThemeChoice(appearance = appearance, source = ColourSource.Custom, custom = SuiteColours.presets[0].second)
        shot("$name-${appearance.name.lowercase()}", choice, computerGreen, content)
    }
    @Test fun homeSynced() = synced("home-computer-colour") { HomeScreen(connected, allowed, a) {} }
    @Test fun appearanceSynced() = synced("appearance-computer-colour") {
        AppearancePane(ThemeChoice(source = ColourSource.Custom, custom = SuiteColours.presets[0].second), computerGreen, connected, a, back)
    }
    @Test fun ownColour() = both("home-own-colour", ColourSource.App) { HomeScreen(connected, allowed, a) {} }
    @Test fun pinkSeed() {
        val choice = ThemeChoice(appearance = appearance, source = ColourSource.Custom, custom = SuiteColours.presets[5].second)
        shot("home-pink-${appearance.name.lowercase()}", choice) { HomeScreen(connected, allowed, a) {} }
    }
}
