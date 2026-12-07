package dev.gooblink

import android.graphics.Bitmap
import androidx.compose.runtime.Composable
import androidx.compose.ui.graphics.asAndroidBitmap
import androidx.compose.ui.test.captureToImage
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.isDialog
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
 * so the look can be checked without a phone; also the Forget dialog and the share confirmation, and a small phone (320 dp) at 200 % font size. Nothing here talks to Bridge or Bluetooth.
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

    private fun shot(name: String, choice: ThemeChoice, shared: SharedColour? = null, dialog: Boolean = false, content: @Composable () -> Unit) {
        rule.setContent { GoobSuiteTheme(choice, GoobAccent.Teal, shared, content) }
        rule.waitForIdle()
        val node = if (dialog) rule.onNode(isDialog()) else rule.onRoot()
        val bmp = node.captureToImage().asAndroidBitmap()
        File(out, "$name.png").outputStream().use { bmp.compress(Bitmap.CompressFormat.PNG, 100, it) }
    }

    private fun both(name: String, source: ColourSource = ColourSource.Custom, dialog: Boolean = false, content: @Composable () -> Unit) {
        // A fixed seed (the suite's blue preset) for "custom", so the pictures don't depend on the test's wallpaper.
        val choice = ThemeChoice(appearance = appearance, source = source, custom = SuiteColours.presets[0].second)
        shot("$name-${appearance.name.lowercase()}", choice, dialog = dialog, content = content)
    }

    /** A small phone (320 dp wide, set by the test's @Config) at the largest font size Android offers (200 %). */
    private fun large(name: String, content: @Composable () -> Unit) = both(name, content = content)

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
    @Test fun pairingWaiting() = both("pairing-waiting") { PairingPane(UiState(pairing = true), allowed, a, back) }
    @Test fun pairingUnpaired() = both("pairing-unpaired") { PairingPane(fresh, Perms(bluetooth = false), a, back) }
    @Test fun forgetDialog() = both("dialog-forget", dialog = true) { ForgetDialog({}, {}) }
    @Test fun shareText() = both("dialog-share-text", dialog = true) {
        ShareSheet(Outgoing.Text("Meeting notes\nBring the second draft\nRoom 4 at three\nAnd the rest"), {}, {})
    }
    @Test fun shareLink() = both("dialog-share-link", dialog = true) { ShareSheet(Outgoing.Link("https://example.com/an/article?id=42"), {}, {}) }
    @Test fun shareFiles() = both("dialog-share-files", dialog = true) {
        ShareSheet(Outgoing.Files(listOf("IMG_0001.jpg", "IMG_0002.jpg", "Report.pdf", "Scan.png", "Notes.txt", "Clip.mp4", "Song.m4a")), {}, {})
    }
    @Test @Config(qualifiers = "w320dp-h1600dp-xhdpi", fontScale = 2f) fun homeLargeFont() = large("home-large-font") { HomeScreen(connected, allowed, a) {} }
    @Test @Config(qualifiers = "w320dp-h1600dp-xhdpi", fontScale = 2f) fun homeUnpairedLargeFont() = large("home-unpaired-large-font") { HomeScreen(fresh, Perms(bluetooth = false), a) {} }
    @Test @Config(qualifiers = "w320dp-h1600dp-xhdpi", fontScale = 2f) fun appearanceLargeFont() = large("appearance-large-font") {
        AppearancePane(ThemeChoice(source = ColourSource.Custom, custom = SuiteColours.presets[0].second), null, connected, a, back)
    }
    @Test @Config(qualifiers = "w320dp-h1600dp-xhdpi", fontScale = 2f) fun pairingLargeFont() = large("pairing-code-large-font") { PairingPane(pairing, allowed, a, back) }
    @Test @Config(qualifiers = "w320dp-h1600dp-xhdpi", fontScale = 2f) fun clipboardLargeFont() = large("clipboard-no-service-large-font") { ClipboardPane(missing, prefs, a, back) }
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
        shot("$name-${appearance.name.lowercase()}", choice, computerGreen, content = content)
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
