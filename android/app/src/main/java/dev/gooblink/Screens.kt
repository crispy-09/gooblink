// The app's screens, drawn with GoobKit (dev.goob.kit) in the same order as the desktop GoobLink: a home screen
// for the computer (its state, quick actions, what it plays), then the settings panes General, Notifications,
// Media, Clipboard, Focus, Continuity, Files, Pairing and Appearance. The screens only show state and call
// `Actions`; MainActivity wires those to Bridge and the system, so the screens can be drawn with made-up state too.

package dev.gooblink

import android.graphics.Bitmap
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.IntrinsicSize
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import dev.goob.kit.Appearance
import dev.goob.kit.ButtonVariant
import dev.goob.kit.ColourSource
import dev.goob.kit.GoobButton
import dev.goob.kit.GoobCard
import dev.goob.kit.GoobIconButton
import dev.goob.kit.GoobMenu
import dev.goob.kit.GoobDialog
import dev.goob.kit.GoobPhoneType
import dev.goob.kit.GroupBlock
import dev.goob.kit.SectionTitle
import dev.goob.kit.GoobIcons
import dev.goob.kit.GoobPane
import dev.goob.kit.GoobRadii
import dev.goob.kit.GoobSpacing
import dev.goob.kit.GoobTheme
import dev.goob.kit.GoobType
import dev.goob.kit.NavRow
import dev.goob.kit.Notice
import dev.goob.kit.NoticeTone
import dev.goob.kit.QuickAction
import dev.goob.kit.RoundIconButton
import dev.goob.kit.RoundStyle
import dev.goob.kit.Segmented
import dev.goob.kit.SettingsGroup
import dev.goob.kit.SettingsRow
import dev.goob.kit.SharedColour
import dev.goob.kit.SuiteColours
import dev.goob.kit.SwitchRow
import dev.goob.kit.ThemeChoice

enum class Screen(val title: String) {
    Home("GoobLink"), General("General"), Notifications("Notifications"), Media("Media"), Clipboard("Clipboard"),
    Focus("Focus"), Continuity("Continuity"), Files("Files"), Pairing("Pairing"), Appearance("Appearance"),
}

/** Where each permission stands. `root` is null until it has been looked at. */
data class Perms(
    val bluetooth: Boolean = true,
    val postNotifications: Boolean = true,
    val listener: Boolean = true,
    val background: Boolean = true,
    val clipService: Boolean = false,
    val call: Boolean = false,
    val root: Boolean? = null,
) {
    /** The pane holding the first missing permission GoobLink can't work without, or null when none is missing. */
    val firstMissing: Screen?
        get() = when {
            !bluetooth || !background -> Screen.General
            !listener || !postNotifications -> Screen.Notifications
            else -> null
        }
}

/** The settings kept on the phone itself (everything else is set on the computer). */
data class PhonePrefs(
    val computerMusicHere: Boolean = true,
    val autoClip: Boolean = true,
    val glyph: Boolean = true,
    val askBeforeSharing: Boolean = true,
    val hasGlyph: Boolean = false,
)

/** What the screens can ask for. MainActivity implements it with Bridge, MacMedia and the system's settings. */
interface Actions {
    fun askBluetooth() {}
    fun askPostNotifications() {}
    fun openListenerSettings() {}
    fun openBackgroundSettings() {}
    fun openAccessibilitySettings() {}
    fun askCall() {}
    fun checkRoot() {}
    fun sendClipboard() {}
    fun lockComputer() {}
    fun musicToComputer() {}
    fun musicToPhone() {}
    fun previous() {}
    fun playPause() {}
    fun next() {}
    fun selectPlayer(pkg: String) {}
    fun stopRinging() {}
    fun carryOn() {}
    fun startPairing() {}
    fun confirmPairing() {}
    fun cancelPairing() {}
    fun forget() {}
    fun setComputerMusicHere(on: Boolean) {}
    fun setAutoClip(on: Boolean) {}
    fun setGlyph(on: Boolean) {}
    fun setAskBeforeSharing(on: Boolean) {}
    fun setTheme(f: (ThemeChoice) -> ThemeChoice) {}
}

private fun computerName(ui: UiState) = ui.macName.ifEmpty { "Computer" }

// ---------- Home ----------

@Composable
fun HomeScreen(ui: UiState, perms: Perms, a: Actions, open: (Screen) -> Unit) {
    val c = GoobTheme.colors
    GoobPane(
        title = if (ui.paired) computerName(ui) else "GoobLink",
        leading = { ComputerBadge(ui) },
        subtitle = { StatusLine(ui) },
    ) {
        if (perms.firstMissing != null || ui.ringing || ui.pairing || !ui.paired) Column(verticalArrangement = Arrangement.spacedBy(GoobSpacing.s4)) {
            perms.firstMissing?.let { pane ->
                Notice("GoobLink is missing a permission it needs.", NoticeTone.Warning, "Allow") { open(pane) }
            }
            if (ui.ringing) Notice("This phone is ringing.", NoticeTone.Warning, "Stop") { a.stopRinging() }
            when {
                ui.pairing -> Notice("Pairing: check the code.", NoticeTone.Info, "Show") { open(Screen.Pairing) }
                !ui.paired -> Notice("No computer is paired yet.", NoticeTone.Info, "Pair") { open(Screen.Pairing) }
            }
        }

        if (ui.paired) {
            QuickActions(ui, a)
        }

        ui.macMedia?.let { ComputerPlaying(it, computerName(ui), a) }

        // The computer out of reach (asleep, or somewhere else): what can still be done without it.
        if (ui.paired && !ui.ready && (ui.macSnap.isNotEmpty() || ui.macSeen > 0)) {
            val ctx = LocalContext.current
            val seen = if (ui.macSeen > 0) "Last connected at " +
                android.text.format.DateFormat.getTimeFormat(ctx).format(java.util.Date(ui.macSeen)) else "Not connected"
            SettingsGroup(title = seen) {
                if (ui.macSnap.isNotEmpty()) {
                    SettingsRow("It was playing", ui.macSnap) {
                        GoobButton("Play here", a::carryOn, icon = GoobIcons.Smartphone)
                    }
                } else SettingsRow("Nothing was playing there")
            }
        }

        SettingsGroup(title = "Settings") {
            NavRow("General", GoobIcons.Settings, { open(Screen.General) }, attention = !perms.bluetooth || !perms.background)
            NavRow("Notifications", GoobIcons.Bell, { open(Screen.Notifications) }, attention = !perms.listener || !perms.postNotifications)
            NavRow("Media", GoobIcons.AudioLines, { open(Screen.Media) })
            NavRow("Clipboard", GoobIcons.Clipboard, { open(Screen.Clipboard) })
            NavRow("Focus", GoobIcons.Moon, { open(Screen.Focus) })
            NavRow("Continuity", GoobIcons.Lock, { open(Screen.Continuity) })
            NavRow("Files", GoobIcons.Folder, { open(Screen.Files) })
            NavRow("Pairing", GoobIcons.Bluetooth, { open(Screen.Pairing) }, value = if (ui.paired) null else "Not paired")
            NavRow("Appearance", GoobIcons.Paintbrush, { open(Screen.Appearance) })
        }
        Text("Which apps' notifications are sent, and most other settings, are chosen in GoobLink on the computer.",
            Modifier.padding(horizontal = GoobSpacing.s5), style = GoobType.md, color = c.text2)
    }
}

/**
 * Send clipboard, music to the computer, lock it: three tiles side by side, or stacked full width when a tile would
 * be too narrow for its name (a small phone, a large font size).
 */
@Composable
private fun QuickActions(ui: UiState, a: Actions) {
    BoxWithConstraints(Modifier.fillMaxWidth()) {
        val tileWidth = (maxWidth - GoobSpacing.s4 * 2) / 3
        val wide = tileWidth.value / LocalDensity.current.fontScale < 104f
        val actions = listOf(
            Triple(GoobIcons.Clipboard, "Send clipboard", a::sendClipboard),
            Triple(GoobIcons.MonitorDown, "Music to computer", a::musicToComputer),
            Triple(GoobIcons.Lock, "Lock computer", a::lockComputer),
        )
        if (wide) Column(verticalArrangement = Arrangement.spacedBy(GoobSpacing.s4)) {
            actions.forEach { (icon, label, run) -> QuickAction(icon, label, run, Modifier.fillMaxWidth(), enabled = ui.ready, wide = true) }
        } else Row(Modifier.fillMaxWidth().height(IntrinsicSize.Min), horizontalArrangement = Arrangement.spacedBy(GoobSpacing.s4)) {
            actions.forEach { (icon, label, run) -> QuickAction(icon, label, run, Modifier.weight(1f).fillMaxHeight(), enabled = ui.ready) }
        }
    }
}

/** The computer as the desktop panel shows the phone: its icon in a round badge, in the accent while connected. */
@Composable
private fun ComputerBadge(ui: UiState) {
    val c = GoobTheme.colors
    Box(Modifier.size(52.dp).clip(CircleShape).background(c.fill), contentAlignment = Alignment.Center) {
        Icon(GoobIcons.Laptop, null, Modifier.size(26.dp), tint = if (ui.ready) c.accentText else c.text2)
    }
}

@Composable
private fun StatusLine(ui: UiState) {
    val c = GoobTheme.colors
    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(GoobSpacing.s2)) {
        val text = when {
            ui.ready -> "Connected"
            ui.pairing -> "Pairing…"
            ui.paired -> "Not in reach"
            else -> "Not paired"
        }
        Text(text, style = GoobType.lg, color = c.text2)
        if (ui.ready && ui.macBattery >= 0) {
            Text("·", style = GoobType.lg, color = c.text2)
            Icon(if (ui.macCharging) GoobIcons.BatteryCharging else GoobIcons.Battery,
                if (ui.macCharging) "Charging" else "Battery", Modifier.size(16.dp), tint = c.text2)
            Text("${ui.macBattery}%", style = GoobType.lg, color = c.text2)
        }
    }
}

@Composable
private fun ComputerPlaying(m: MacMediaState, name: String, a: Actions) {
    val c = GoobTheme.colors
    Column(verticalArrangement = Arrangement.spacedBy(GoobSpacing.s4)) {
        SectionTitle("Playing on $name")
        GoobCard {
            Column(Modifier.padding(GoobSpacing.s6), verticalArrangement = Arrangement.spacedBy(GoobSpacing.s6)) {
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(GoobSpacing.s5)) {
                    Artwork(m.art)
                    Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                        Text(m.title, style = GoobType.xl, color = c.text, maxLines = 1, overflow = TextOverflow.Ellipsis)
                        if (m.artist.isNotEmpty()) Text(m.artist, style = GoobType.base, color = c.text2, maxLines = 1, overflow = TextOverflow.Ellipsis)
                        // More than one player there: which of them to show and control.
                        if (m.sessions.size > 1) PlayerChooser(m, a)
                        else if (m.app.isNotEmpty()) Text(m.app, style = GoobType.md, color = c.text2, maxLines = 1, overflow = TextOverflow.Ellipsis)
                    }
                }
                Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(GoobSpacing.s7, Alignment.CenterHorizontally),
                    verticalAlignment = Alignment.CenterVertically) {
                    GoobIconButton(GoobIcons.SkipBack, "Previous", a::previous)
                    RoundIconButton(if (m.playing) GoobIcons.Pause else GoobIcons.Play, if (m.playing) "Pause" else "Play",
                        a::playPause, style = RoundStyle.Accent, size = 56.dp)
                    GoobIconButton(GoobIcons.SkipForward, "Next", a::next)
                }
                GoobButton("Play on this phone", a::musicToPhone, icon = GoobIcons.Smartphone, modifier = Modifier.fillMaxWidth())
            }
        }
    }
}

@Composable
private fun Artwork(art: Bitmap?) {
    val c = GoobTheme.colors
    if (art != null) Image(art.asImageBitmap(), null, Modifier.size(64.dp).clip(GoobRadii.lg))
    else Box(Modifier.size(64.dp).clip(GoobRadii.lg).background(c.fill), contentAlignment = Alignment.Center) {
        Icon(GoobIcons.AudioLines, null, Modifier.size(22.dp), tint = c.text3)
    }
}

@Composable
private fun PlayerChooser(m: MacMediaState, a: Actions) {
    val c = GoobTheme.colors
    var open by remember { mutableStateOf(false) }
    Box {
        Row(
            Modifier.offset(x = -GoobSpacing.s3).clip(GoobRadii.full).clickable(role = Role.Button) { open = true }
                .heightIn(min = 40.dp).padding(horizontal = GoobSpacing.s3),
            verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(GoobSpacing.s1),
        ) {
            Text(m.app.ifEmpty { "Player" }, style = GoobType.md, color = c.text2, maxLines = 1)
            Icon(GoobIcons.ChevronDown, "Choose the player", Modifier.size(16.dp), tint = c.text2)
        }
        GoobMenu(open, { open = false }) {
            ChooserItem("Whatever plays", m.sel.isEmpty()) { open = false; a.selectPlayer("") }
            m.sessions.forEach { (pkg, name) -> ChooserItem(name, m.sel == pkg) { open = false; a.selectPlayer(pkg) } }
        }
    }
}

@Composable
private fun ChooserItem(label: String, chosen: Boolean, onClick: () -> Unit) {
    val c = GoobTheme.colors
    DropdownMenuItem(
        text = { Text(label, style = GoobType.base, color = c.text) },
        onClick = onClick,
        leadingIcon = { Box(Modifier.size(18.dp)) { if (chosen) Icon(GoobIcons.Check, "Chosen", Modifier.size(18.dp), tint = c.accentText) } },
    )
}

// ---------- Settings panes ----------

/** A permission in the pane it serves: allowed (a check), or a button that leads to where it is given. */
@Composable
private fun PermissionRow(title: String, why: String, ok: Boolean, button: String = "Allow", onAllow: () -> Unit) {
    val c = GoobTheme.colors
    SettingsRow(title, why, inline = ok) {
        if (ok) Icon(GoobIcons.Check, "Allowed", Modifier.size(22.dp), tint = c.text2)
        else GoobButton(button, onAllow, ButtonVariant.Primary)
    }
}

@Composable
fun GeneralPane(perms: Perms, a: Actions, back: () -> Unit) = GoobPane("General", back) {
    SettingsGroup(title = "Connection", footer = "GoobLink keeps a quiet Bluetooth link to the computer; both are needed for it to work.") {
        PermissionRow("Bluetooth", "To reach the computer.", perms.bluetooth, onAllow = a::askBluetooth)
        PermissionRow("Run in the background", "So Android doesn't stop the link to save battery.", perms.background, onAllow = a::openBackgroundSettings)
    }
}

@Composable
fun NotificationsPane(perms: Perms, a: Actions, back: () -> Unit) = GoobPane("Notifications", back) {
    SettingsGroup(title = "To the computer", footer = "Which apps' notifications are sent is chosen on the computer.") {
        PermissionRow("Notification access", "Sends notifications and what plays to the computer, and switches Do Not Disturb.",
            perms.listener, onAllow = a::openListenerSettings)
    }
    SettingsGroup(title = "On this phone") {
        PermissionRow("Show notifications", "For the computer's music controls, pages and files from it, and ringing the phone.",
            perms.postNotifications, onAllow = a::askPostNotifications)
    }
}

@Composable
fun MediaPane(prefs: PhonePrefs, a: Actions, back: () -> Unit) = GoobPane("Media", back) {
    SettingsGroup(title = "The computer's music",
        footer = "Moving music between the two, and which of this phone's players the computer shows, are set on the computer.") {
        SwitchRow("Show it on this phone", prefs.computerMusicHere, a::setComputerMusicHere,
            description = "As a player in the notification shade and on the lock screen.")
    }
}

@Composable
fun ClipboardPane(perms: Perms, prefs: PhonePrefs, a: Actions, back: () -> Unit) = GoobPane("Clipboard", back) {
    SettingsGroup(footer = "Passwords, and anything copied in a password manager, are never sent. The Quick Settings tile sends the clipboard by hand.") {
        SwitchRow("Send what I copy to the computer", prefs.autoClip && perms.clipService, a::setAutoClip, enabled = perms.clipService,
            description = if (perms.clipService) null else "Needs the clipboard service below.")
    }
    SettingsGroup(footer = "Android lets apps see the clipboard in the background only this way. In the list that opens, choose GoobLink clipboard.") {
        PermissionRow("Clipboard service", "Notices a copy and sends it.", perms.clipService, "Turn on", a::openAccessibilitySettings)
    }
}

@Composable
fun FocusPane(perms: Perms, a: Actions, back: () -> Unit) = GoobPane("Focus", back) {
    SettingsGroup(footer = "Do Not Disturb follows the computer, and the phone can stay quiet while you are at it. Both are switched on the computer.") {
        PermissionRow("Do Not Disturb", "Needs notification access.", perms.listener, onAllow = a::openListenerSettings)
    }
}

@Composable
fun ContinuityPane(ui: UiState, perms: Perms, a: Actions, back: () -> Unit) = GoobPane("Continuity", back) {
    SettingsGroup(footer = "Locking when the phone leaves, and pages opened on the other device, are set on the computer.") {
        SettingsRow("Lock the computer") { GoobButton("Lock", a::lockComputer, icon = GoobIcons.Lock, enabled = ui.ready) }
    }
    SettingsGroup(title = "Calls from the computer", footer = "Without it the dialler opens with the number filled in.") {
        PermissionRow("Phone", "Places calls started on the computer straight away.", perms.call, onAllow = a::askCall)
    }
    SettingsGroup(footer = "With the clipboard service on, a call or the camera asked for from the computer opens without a tap.") {
        PermissionRow("Clipboard service", "Opens what the computer asks for.", perms.clipService, "Turn on", a::openAccessibilitySettings)
    }
}

@Composable
fun FilesPane(perms: Perms, prefs: PhonePrefs, a: Actions, back: () -> Unit) = GoobPane("Files", back) {
    SettingsGroup(footer = "Share a file or picture and choose GoobLink to send it. Where files go, and by which way, is set on the computer.") {
        if (prefs.hasGlyph) SwitchRow("File progress on the Glyph Matrix", prefs.glyph, a::setGlyph,
            description = "A ring on the back fills as a file crosses.")
        else SettingsRow("Files from the computer", "Saved in Downloads.")
    }
    SettingsGroup(title = "Sharing to the computer") {
        SwitchRow("Ask before sending to the computer", prefs.askBeforeSharing, a::setAskBeforeSharing,
            description = "Shows what another app shared (text, a link, files) with Send and Cancel before it goes.")
    }
    SettingsGroup(title = "Away from shared Wi-Fi",
        footer = "Only on a rooted phone: allow GoobLink in your root manager (KernelSU, Magisk), then check again.") {
        val why = when (perms.root) {
            true -> "The phone starts its own Wi-Fi network for files, its screen and the hotspot button."
            false -> "Not allowed."
            null -> "Checking…"
        }
        PermissionRow("Root", why, perms.root == true, "Check", a::checkRoot)
    }
}

@Composable
fun PairingPane(ui: UiState, perms: Perms, a: Actions, back: () -> Unit) {
    val c = GoobTheme.colors
    var forgetting by remember { mutableStateOf(false) }
    GoobPane("Pairing", back) {
        SettingsGroup {
            SettingsRow(if (ui.paired) computerName(ui) else "No computer paired",
                when {
                    ui.ready -> "Connected"
                    ui.pairing -> "Pairing…"
                    ui.paired -> "Connects by itself when the computer is near and GoobLink runs on it."
                    else -> "Open GoobLink on the computer, choose Pair a phone, then pair here."
                }) {
                when {
                    ui.paired -> GoobButton("Forget", { forgetting = true }, ButtonVariant.Danger)
                    !ui.pairing -> GoobButton("Pair", a::startPairing, ButtonVariant.Primary, enabled = perms.bluetooth)
                }
            }
        }
        if (!perms.bluetooth && !ui.paired) Notice("Pairing needs Bluetooth.", NoticeTone.Warning, "Allow", a::askBluetooth)

        if (ui.pairing) SettingsGroup(title = "Pairing") {
            GroupBlock(horizontalAlignment = Alignment.CenterHorizontally) {
                val code = ui.pairCode
                if (code == null) {
                    Text("Waiting for the computer. In GoobLink there, open Pairing and choose Pair a phone.",
                        style = GoobType.base, color = c.text2, textAlign = androidx.compose.ui.text.style.TextAlign.Center)
                    GoobButton("Cancel", a::cancelPairing)
                } else {
                    Text(code.chunked(3).joinToString(" "), style = GoobPhoneType.paneTitle.copy(fontSize = 40.sp, lineHeight = 48.sp, letterSpacing = 2.sp),
                        color = c.text, modifier = Modifier.semantics { contentDescription = "Pairing code $code" })
                    if (ui.pairConfirmed) {
                        Text("Now confirm on the computer.", style = GoobType.base, color = c.text2, textAlign = androidx.compose.ui.text.style.TextAlign.Center)
                        GoobButton("Cancel", a::cancelPairing)
                    } else {
                        Text("Is this the code on the computer?", style = GoobType.base, color = c.text2, textAlign = androidx.compose.ui.text.style.TextAlign.Center)
                        FlowRow(horizontalArrangement = Arrangement.spacedBy(GoobSpacing.s4, Alignment.CenterHorizontally),
                            verticalArrangement = Arrangement.spacedBy(GoobSpacing.s2)) {
                            GoobButton("It doesn't", a::cancelPairing)
                            GoobButton("It matches", a::confirmPairing, ButtonVariant.Primary, icon = GoobIcons.Check)
                        }
                    }
                }
            }
        }
    }
    if (forgetting) ForgetDialog({ forgetting = false }, { forgetting = false; a.forget() })
}

@Composable
fun ForgetDialog(dismiss: () -> Unit, forget: () -> Unit) = GoobDialog(
    "Forget this computer?",
    "Nothing is sent between the two until they are paired again. Forget the phone in GoobLink on the computer as well.",
    dismiss,
) {
    GoobButton("Cancel", dismiss)
    GoobButton("Forget", forget, ButtonVariant.Danger)
}

@Composable
fun AppearancePane(choice: ThemeChoice, shared: SharedColour?, ui: UiState, a: Actions, back: () -> Unit) = GoobPane("Appearance", back) {
    val c = GoobTheme.colors
    val computer = computerName(ui)
    val matching = choice.matchShared && shared != null
    SettingsGroup {
        SettingsRow("Appearance") {
            Segmented(listOf(Appearance.System to "System", Appearance.Light to "Light", Appearance.Dark to "Dark"), choice.appearance) { v ->
                a.setTheme { it.copy(appearance = v) }
            }
        }
    }
    SettingsGroup(title = "Colour", footer = if (matching) null else when (choice.source) {
        ColourSource.Wallpaper -> "The colour Android takes from your wallpaper, or the one picked in Wallpaper & style."
        ColourSource.Custom -> "GoobLink uses this colour."
        ColourSource.App -> "GoobLink's own teal, without tinted backgrounds."
    }) {
        SwitchRow("Match the computer's colours", choice.matchShared, { on -> a.setTheme { it.copy(matchShared = on) } },
            description = when {
                !choice.matchShared -> null
                shared != null -> "The colour and tint set on $computer. Light or dark stays this phone's."
                else -> "Once $computer shares its colour. Until then, the colour chosen below."
            })
        if (matching) return@SettingsGroup
        // The title above the choices: three of them don't fit beside it on a narrow phone.
        GroupBlock {
            Text("Colour from", style = GoobType.lg.copy(fontSize = 16.sp, lineHeight = 22.sp), color = c.text)
            Segmented(listOf(ColourSource.Wallpaper to "Wallpaper", ColourSource.Custom to "One colour", ColourSource.App to "GoobLink's own"),
                choice.source, fill = true) { v -> a.setTheme { it.copy(source = v) } }
        }
        if (choice.source == ColourSource.Custom) {
            GroupBlock {
                FlowRow(horizontalArrangement = Arrangement.spacedBy(GoobSpacing.s4), verticalArrangement = Arrangement.spacedBy(GoobSpacing.s4)) {
                    SuiteColours.presets.forEach { (name, colour) ->
                        val on = choice.custom == colour
                        Box(
                            Modifier.size(40.dp).clip(CircleShape)
                                .border(if (on) 2.dp else 0.dp, if (on) c.text else Color.Transparent, CircleShape)
                                .padding(if (on) 4.dp else 0.dp).clip(CircleShape).background(Color(colour))
                                .clickable(role = Role.RadioButton) { a.setTheme { it.copy(custom = colour) } }
                                .semantics { contentDescription = name },
                        )
                    }
                }
            }
        }
        if (choice.source != ColourSource.App) {
            SwitchRow("Tint backgrounds", choice.tint, { on -> a.setTheme { it.copy(tint = on) } },
                description = "A faint touch of the colour in the backgrounds.")
        }
    }
}
