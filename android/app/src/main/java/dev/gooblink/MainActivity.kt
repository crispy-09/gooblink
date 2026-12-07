package dev.gooblink

import android.Manifest
import android.annotation.SuppressLint
import android.content.ComponentName
import android.content.Intent
import android.content.pm.PackageManager
import android.graphics.Color as AColor
import android.net.Uri
import android.os.Bundle
import android.os.PowerManager
import android.provider.Settings
import androidx.activity.ComponentActivity
import androidx.activity.SystemBarStyle
import androidx.activity.compose.BackHandler
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import dev.goob.kit.GoobAccent
import dev.goob.kit.GoobSuiteTheme
import dev.goob.kit.GoobTheme
import dev.goob.kit.ThemeChoice
import dev.goob.kit.ThemeStore

class MainActivity : ComponentActivity(), Actions {
    /** Bumped whenever a permission may have changed, so the screens read them again. */
    private var tick by mutableIntStateOf(0)
    private lateinit var theme: ThemeStore
    private var prefs by mutableStateOf(PhonePrefs())

    private val askPermissions = registerForActivityResult(ActivityResultContracts.RequestMultiplePermissions()) {
        tick++
        startBridge()
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        theme = ThemeStore(this)
        prefs = readPrefs()
        setContent {
            GoobSuiteTheme(theme.choice, GoobAccent.Teal, Bridge.computerColour) {
                val dark = GoobTheme.colors.isDark
                LaunchedEffect(dark) {
                    val bars = if (dark) SystemBarStyle.dark(AColor.TRANSPARENT) else SystemBarStyle.light(AColor.TRANSPARENT, AColor.TRANSPARENT)
                    enableEdgeToEdge(bars, bars)
                }
                App()
            }
        }
    }

    override fun onResume() {
        super.onResume()
        checkRoot()
        tick++
        startBridge()
    }

    private fun startBridge() {
        Bridge.ensureLink()
        BridgeService.start(this)
    }

    private fun readPrefs() = PhonePrefs(
        computerMusicHere = Bridge.store.macMediaOnPhone,
        autoClip = Bridge.store.autoClip,
        glyph = Bridge.store.glyph,
        askBeforeSharing = Bridge.store.askBeforeSharing,
        hasGlyph = android.os.Build.MANUFACTURER.equals("Nothing", ignoreCase = true),
    )

    private fun granted(p: String) = checkSelfPermission(p) == PackageManager.PERMISSION_GRANTED

    private fun listenerEnabled(): Boolean {
        val on = Settings.Secure.getString(contentResolver, "enabled_notification_listeners") ?: return false
        return on.split(':').any { ComponentName.unflattenFromString(it)?.packageName == packageName }
    }

    private fun perms() = Perms(
        bluetooth = Bridge.hasBluetoothPermission(),
        postNotifications = granted(Manifest.permission.POST_NOTIFICATIONS),
        listener = listenerEnabled(),
        background = getSystemService(PowerManager::class.java).isIgnoringBatteryOptimizations(packageName),
        clipService = ClipWatcher.running,
        call = granted(Manifest.permission.CALL_PHONE),
        root = rootOk,
    )

    @Composable
    private fun App() {
        @Suppress("UNUSED_VARIABLE") val t = tick
        // Things granted outside the app (the accessibility service, root) change without telling it: look again now and then.
        LaunchedEffect(Unit) { while (true) { kotlinx.coroutines.delay(2000); tick++ } }
        val ui = Bridge.ui
        val perms = perms()
        var screen by rememberSaveable { mutableStateOf(Screen.Home) }
        val back = { screen = Screen.Home }
        BackHandler(enabled = screen != Screen.Home) { back() }
        when (screen) {
            Screen.Home -> HomeScreen(ui, perms, this) { screen = it }
            Screen.General -> GeneralPane(perms, this, back)
            Screen.Notifications -> NotificationsPane(perms, this, back)
            Screen.Media -> MediaPane(prefs, this, back)
            Screen.Clipboard -> ClipboardPane(perms, prefs, this, back)
            Screen.Focus -> FocusPane(perms, this, back)
            Screen.Continuity -> ContinuityPane(ui, perms, this, back)
            Screen.Files -> FilesPane(perms, prefs, this, back)
            Screen.Pairing -> PairingPane(ui, perms, this, back)
            Screen.Appearance -> AppearancePane(theme.choice, Bridge.computerColour, ui, this, back)
        }
    }

    // ---------- Actions ----------

    override fun askBluetooth() = askPermissions.launch(arrayOf(Manifest.permission.BLUETOOTH_CONNECT, Manifest.permission.BLUETOOTH_ADVERTISE))
    override fun askPostNotifications() = askPermissions.launch(arrayOf(Manifest.permission.POST_NOTIFICATIONS))
    override fun askCall() = askPermissions.launch(arrayOf(Manifest.permission.CALL_PHONE))
    override fun openListenerSettings() = startActivity(Intent(Settings.ACTION_NOTIFICATION_LISTENER_SETTINGS))
    override fun openAccessibilitySettings() = startActivity(Intent(Settings.ACTION_ACCESSIBILITY_SETTINGS))

    @SuppressLint("BatteryLife")
    override fun openBackgroundSettings() =
        startActivity(Intent(Settings.ACTION_REQUEST_IGNORE_BATTERY_OPTIMIZATIONS, Uri.parse("package:$packageName")))

    override fun sendClipboard() = startActivity(Intent(this, ClipStopOver::class.java))
    override fun lockComputer() = Bridge.lockMac()
    override fun musicToComputer() = Bridge.handoff("mac")
    override fun musicToPhone() = Bridge.handoff("phone")
    override fun previous() { MacMedia.prev() }
    override fun playPause() { MacMedia.toggle() }
    override fun next() { MacMedia.next() }
    override fun selectPlayer(pkg: String) { MacMedia.select(pkg) }
    override fun stopRinging() = Ringer.stop()
    override fun carryOn() {
        if (!MacSnap.carryOn()) android.widget.Toast.makeText(this, "Nothing recent from the computer to play", android.widget.Toast.LENGTH_SHORT).show()
    }
    override fun startPairing() = Bridge.startPairing()
    override fun confirmPairing() = Bridge.confirmPairing()
    override fun cancelPairing() = Bridge.cancelPairing()
    override fun forget() = Bridge.forgetMac()

    override fun setComputerMusicHere(on: Boolean) {
        Bridge.store.macMediaOnPhone = on; prefs = prefs.copy(computerMusicHere = on); MacMedia.settingChanged()
    }
    override fun setAutoClip(on: Boolean) {
        Bridge.store.autoClip = on; prefs = prefs.copy(autoClip = on); Bridge.sendStatus()
    }
    override fun setGlyph(on: Boolean) {
        Bridge.store.glyph = on; prefs = prefs.copy(glyph = on)
    }
    override fun setAskBeforeSharing(on: Boolean) {
        Bridge.store.askBeforeSharing = on; prefs = prefs.copy(askBeforeSharing = on)
    }
    override fun setTheme(f: (ThemeChoice) -> ThemeChoice) = theme.update(f)

    /** Null until looked at. Asking `su` is the only way to know, and it takes a moment, so it runs off the main thread. */
    private var rootOk by mutableStateOf<Boolean?>(null)

    override fun checkRoot() {
        kotlin.concurrent.thread {
            val ok = DirectLink.hasRoot()
            runOnUiThread { rootOk = ok }
        }
    }
}
