package dev.gooblink

import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import android.Manifest
import android.annotation.SuppressLint
import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.net.Uri
import android.os.Bundle
import android.os.PowerManager
import android.provider.Settings
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawingPadding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Button
import androidx.compose.material3.Card
import androidx.compose.material3.FilledTonalButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Surface
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.dynamicDarkColorScheme
import androidx.compose.material3.dynamicLightColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp

class MainActivity : ComponentActivity() {
    /** Bumped whenever a permission may have changed, so the checklist is read again. */
    private var tick by mutableIntStateOf(0)

    private val askPermissions = registerForActivityResult(ActivityResultContracts.RequestMultiplePermissions()) {
        tick++
        startBridge()
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        setContent {
            val dark = isSystemInDarkTheme()
            MaterialTheme(colorScheme = if (dark) dynamicDarkColorScheme(this) else dynamicLightColorScheme(this)) {
                Surface(Modifier.fillMaxSize(), color = MaterialTheme.colorScheme.background) { Screen() }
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

    private fun granted(p: String) = checkSelfPermission(p) == PackageManager.PERMISSION_GRANTED

    private fun listenerEnabled(): Boolean {
        val on = Settings.Secure.getString(contentResolver, "enabled_notification_listeners") ?: return false
        return on.split(':').any { ComponentName.unflattenFromString(it)?.packageName == packageName }
    }

    @SuppressLint("BatteryLife")
    @Composable
    private fun Screen() {
        val ui = Bridge.ui
        @Suppress("UNUSED_VARIABLE") val t = tick
        // Things granted outside the app (the accessibility service, root) change without telling it: look again now and then.
        androidx.compose.runtime.LaunchedEffect(Unit) { while (true) { kotlinx.coroutines.delay(2000); tick++ } }
        val needBt = !Bridge.hasBluetoothPermission()
        val needPost = !granted(Manifest.permission.POST_NOTIFICATIONS)
        val needListener = !listenerEnabled()
        val needBattery = !getSystemService(PowerManager::class.java).isIgnoringBatteryOptimizations(packageName)

        Column(
            Modifier.fillMaxSize().safeDrawingPadding().verticalScroll(rememberScrollState()).padding(20.dp),
            verticalArrangement = Arrangement.spacedBy(16.dp),
        ) {
            Text("GoobLink", style = MaterialTheme.typography.headlineMedium, fontWeight = FontWeight.SemiBold)

            // Connection
            Card(Modifier.fillMaxWidth()) {
                Row(Modifier.padding(16.dp), verticalAlignment = Alignment.CenterVertically) {
                    val color = when {
                        ui.ready -> Color(0xFF2E9E5B)
                        ui.paired -> Color(0xFFD99A26)
                        else -> MaterialTheme.colorScheme.outline
                    }
                    Box(Modifier.size(12.dp).background(color, CircleShape))
                    Spacer(Modifier.width(12.dp))
                    Column(Modifier.weight(1f)) {
                        Text(
                            when {
                                ui.ready -> "Connected to ${ui.macName.ifEmpty { "your Mac" }}"
                                ui.paired -> "Waiting for ${ui.macName.ifEmpty { "your Mac" }}"
                                else -> "Not paired"
                            },
                            style = MaterialTheme.typography.titleMedium,
                        )
                        val sub = when {
                            ui.ready && ui.macBattery >= 0 -> "Mac battery ${ui.macBattery}%" + if (ui.macCharging) ", charging" else ""
                            ui.paired && !ui.ready -> "Connects by itself when the Mac is near and GoobLink is running on it"
                            !ui.paired -> "Open GoobLink on your Mac, choose Pair, then tap Pair here"
                            else -> null
                        }
                        if (sub != null) Text(sub, style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
                    }
                }
            }

            // With something essential missing the permissions (at the bottom) are the first thing to do.
            if (needBt || needPost || needListener || needBattery) {
                Card(Modifier.fillMaxWidth()) {
                    Text("GoobLink is missing a permission it needs. They are listed under Permissions, below.",
                        Modifier.padding(16.dp), style = MaterialTheme.typography.bodyMedium)
                }
            }

            // Pairing
            if (ui.pairing) {
                Card(Modifier.fillMaxWidth()) {
                    Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
                        val code = ui.pairCode
                        if (code == null) {
                            Text("Waiting for your Mac", style = MaterialTheme.typography.titleMedium)
                            Text("On the Mac, open GoobLink → Settings → Pairing and choose Pair.", style = MaterialTheme.typography.bodyMedium)
                            TextButton(onClick = { Bridge.cancelPairing() }) { Text("Cancel") }
                        } else {
                            Text("Is this the code on your Mac?", style = MaterialTheme.typography.titleMedium)
                            Text(code.chunked(3).joinToString(" "), fontSize = 40.sp, fontFamily = FontFamily.Monospace, fontWeight = FontWeight.Bold)
                            if (ui.pairConfirmed) {
                                Text("Now confirm on the Mac.", style = MaterialTheme.typography.bodyMedium)
                                TextButton(onClick = { Bridge.cancelPairing() }) { Text("Cancel") }
                            } else Row(horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                                Button(onClick = { Bridge.confirmPairing() }) { Text("It matches") }
                                OutlinedButton(onClick = { Bridge.cancelPairing() }) { Text("It doesn't") }
                            }
                        }
                    }
                }
            } else if (!ui.paired) {
                Button(onClick = { Bridge.startPairing() }, enabled = !needBt, modifier = Modifier.fillMaxWidth()) { Text("Pair with a Mac") }
            }

            // Playing on the Mac
            ui.macMedia?.let { m ->
                Card(Modifier.fillMaxWidth()) {
                    Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            Text("Playing on your Mac", Modifier.weight(1f), style = MaterialTheme.typography.labelLarge, color = MaterialTheme.colorScheme.onSurfaceVariant)
                            // More than one player there: which of them to show and control.
                            if (m.sessions.size > 1) {
                                var choosing by remember { mutableStateOf(false) }
                                Box {
                                    TextButton(onClick = { choosing = true }) { Text((m.app.ifEmpty { "Player" }) + " ▾") }
                                    androidx.compose.material3.DropdownMenu(expanded = choosing, onDismissRequest = { choosing = false }) {
                                        androidx.compose.material3.DropdownMenuItem(
                                            text = { Text(if (m.sel.isEmpty()) "✓ Whatever is playing" else "Whatever is playing") },
                                            onClick = { choosing = false; MacMedia.select("") })
                                        m.sessions.forEach { (pkg, name) ->
                                            androidx.compose.material3.DropdownMenuItem(
                                                text = { Text(if (m.sel == pkg) "✓ $name" else name) },
                                                onClick = { choosing = false; MacMedia.select(pkg) })
                                        }
                                    }
                                }
                            }
                        }
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            m.art?.let {
                                Image(it.asImageBitmap(), null, Modifier.size(56.dp).clip(RoundedCornerShape(8.dp)))
                                Spacer(Modifier.width(12.dp))
                            }
                            Column(Modifier.weight(1f)) {
                                Text(m.title, style = MaterialTheme.typography.titleMedium, maxLines = 1, overflow = TextOverflow.Ellipsis)
                                if (m.artist.isNotEmpty()) Text(m.artist, style = MaterialTheme.typography.bodyMedium, maxLines = 1, overflow = TextOverflow.Ellipsis)
                            }
                        }
                        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp, Alignment.CenterHorizontally)) {
                            FilledTonalButton(onClick = { MacMedia.prev() }) { Transport("prev", "Previous") }
                            Button(onClick = { MacMedia.toggle() }) { Transport(if (m.playing) "pause" else "play", if (m.playing) "Pause" else "Play") }
                            FilledTonalButton(onClick = { MacMedia.next() }) { Transport("next", "Next") }
                        }
                        OutlinedButton(onClick = { Bridge.handoff("phone") }, modifier = Modifier.fillMaxWidth()) { Text("Continue on this phone") }
                    }
                }
            }

            if (ui.ready) {
                FilledTonalButton(onClick = { Bridge.handoff("mac") }, modifier = Modifier.fillMaxWidth()) { Text("Continue music on Mac") }
                Row(horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                    FilledTonalButton(onClick = { startActivity(Intent(this@MainActivity, ClipActivity::class.java)) }, modifier = Modifier.weight(1f)) {
                        Text("Clipboard to Mac")
                    }
                    FilledTonalButton(onClick = { Bridge.lockMac() }, modifier = Modifier.weight(1f)) { Text("Lock Mac") }
                }
            }
            if (ui.ringing) Button(onClick = { Ringer.stop() }, modifier = Modifier.fillMaxWidth()) { Text("Stop ringing") }

            // The Mac out of reach (asleep, or somewhere else): what can still be done without it.
            if (ui.paired && !ui.ready && (ui.macSnap.isNotEmpty() || ui.macSeen > 0)) {
                Card(Modifier.fillMaxWidth()) {
                    Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                        Text(if (ui.macSeen > 0) "Mac last connected at " + android.text.format.DateFormat.getTimeFormat(this@MainActivity).format(java.util.Date(ui.macSeen))
                             else "Mac not connected", style = MaterialTheme.typography.titleMedium)
                        if (ui.macSnap.isNotEmpty()) {
                            Text("It was playing ${ui.macSnap}.", style = MaterialTheme.typography.bodyMedium, maxLines = 2, overflow = TextOverflow.Ellipsis)
                            OutlinedButton(onClick = {
                                if (!MacSnap.carryOn()) android.widget.Toast.makeText(this@MainActivity, "Nothing recent from the Mac to play", android.widget.Toast.LENGTH_SHORT).show()
                            }, modifier = Modifier.fillMaxWidth()) { Text("Continue it on this phone") }
                        }
                    }
                }
            }

            if (ui.paired) Card(Modifier.fillMaxWidth()) { Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
                Text("On this phone", style = MaterialTheme.typography.titleMedium)
                var onPhone by remember { mutableStateOf(Bridge.store.macMediaOnPhone) }
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Column(Modifier.weight(1f)) {
                        Text("Show the Mac's music on this phone", style = MaterialTheme.typography.bodyLarge)
                        Text("As a media player in the notification shade and on the lock screen.", style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
                    }
                    Switch(checked = onPhone, onCheckedChange = { onPhone = it; Bridge.store.macMediaOnPhone = it; MacMedia.settingChanged() })
                }
                var autoClip by remember { mutableStateOf(Bridge.store.autoClip) }
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Column(Modifier.weight(1f)) {
                        Text("Send what I copy to the Mac automatically", style = MaterialTheme.typography.bodyLarge)
                        Text(
                            if (ClipWatcher.running) "Passwords, and anything copied in a password manager, are never sent."
                            else "Needs the clipboard accessibility service (under Permissions, below): Android doesn't let apps see the clipboard in the background any other way.",
                            style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                    }
                    Switch(checked = autoClip && ClipWatcher.running, enabled = ClipWatcher.running,
                        onCheckedChange = { autoClip = it; Bridge.store.autoClip = it; Bridge.sendStatus() })
                }
                if (android.os.Build.MANUFACTURER.equals("Nothing", ignoreCase = true)) {
                    var glyph by remember { mutableStateOf(Bridge.store.glyph) }
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Column(Modifier.weight(1f)) {
                            Text("Show file progress on the Glyph Matrix", style = MaterialTheme.typography.bodyLarge)
                            Text("A ring on the back of the phone fills as a file crosses.", style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
                        }
                        Switch(checked = glyph, onCheckedChange = { glyph = it; Bridge.store.glyph = it })
                    }
                }
                Text(
                    "Everything else, including which apps' notifications are sent, is set in GoobLink on the Mac.",
                    style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            } }
            if (ui.paired) {
                var forgetting by remember { mutableStateOf(false) }
                TextButton(onClick = { forgetting = true }) { Text("Forget this Mac") }
                if (forgetting) {
                    androidx.compose.material3.AlertDialog(
                        onDismissRequest = { forgetting = false },
                        title = { Text("Forget this Mac?") },
                        text = { Text("Nothing is sent between the two until you pair them again. Choose Unpair in GoobLink on the Mac as well.") },
                        confirmButton = { TextButton(onClick = { forgetting = false; Bridge.forgetMac() }) { Text("Forget") } },
                        dismissButton = { TextButton(onClick = { forgetting = false }) { Text("Cancel") } },
                    )
                }
            }

            // Every permission the app can use, with where it stands: folded away at the bottom once the essential
            // ones are in place. The first four are needed for it to work at all; the rest each unlock one thing.
            val missing = listOf(needBt, needPost, needListener, needBattery).count { it }
            val optionalOff = listOf(!ClipWatcher.running, !granted(Manifest.permission.CALL_PHONE), rootOk != true).count { it }
            var open by remember { mutableStateOf(missing > 0) }
            Card(Modifier.fillMaxWidth()) {
                Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
                    Row(Modifier.fillMaxWidth().clickable { open = !open }, verticalAlignment = Alignment.CenterVertically) {
                        Column(Modifier.weight(1f)) {
                            Text("Permissions", style = MaterialTheme.typography.titleMedium)
                            Text(
                                when {
                                    missing > 0 -> "$missing needed"
                                    optionalOff > 0 -> "All that are needed are allowed · $optionalOff optional off"
                                    else -> "All allowed"
                                },
                                style = MaterialTheme.typography.bodyMedium,
                                color = if (missing > 0) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurfaceVariant,
                            )
                        }
                        Text(if (open) "Hide" else "Show", style = MaterialTheme.typography.labelLarge, color = MaterialTheme.colorScheme.primary)
                    }
                    if (open || missing > 0) {
                        Perm("Bluetooth", "To reach your Mac.", !needBt) {
                            askPermissions.launch(arrayOf(Manifest.permission.BLUETOOTH_CONNECT, Manifest.permission.BLUETOOTH_ADVERTISE))
                        }
                        Perm("Notification access", "To send notifications and what's playing to your Mac, and to switch Do Not Disturb.", !needListener) {
                            startActivity(Intent(Settings.ACTION_NOTIFICATION_LISTENER_SETTINGS))
                        }
                        Perm("Show notifications", "For the Mac's music controls, pages and files from the Mac, and Find my phone.", !needPost) {
                            askPermissions.launch(arrayOf(Manifest.permission.POST_NOTIFICATIONS))
                        }
                        Perm("Run in the background", "So the system doesn't stop the connection to save battery.", !needBattery) {
                            startActivity(Intent(Settings.ACTION_REQUEST_IGNORE_BATTERY_OPTIMIZATIONS, Uri.parse("package:$packageName")))
                        }
                        Text("Optional", style = MaterialTheme.typography.labelLarge, color = MaterialTheme.colorScheme.onSurfaceVariant)
                        Perm("Clipboard accessibility service",
                            "Sends what you copy to the Mac by itself, and lets a call or the camera asked for from the Mac open without a tap. In the list that opens, choose GoobLink clipboard.",
                            ClipWatcher.running) { startActivity(Intent(Settings.ACTION_ACCESSIBILITY_SETTINGS)) }
                        Perm("Phone",
                            "Calls started from the Mac are placed straight away. Without it the dialler opens with the number filled in.",
                            granted(Manifest.permission.CALL_PHONE)) { askPermissions.launch(arrayOf(Manifest.permission.CALL_PHONE)) }
                        Perm("Root",
                            when (rootOk) {
                                true -> "Lets the phone start its own Wi-Fi network for the Mac to join: for files, the phone's screen and the hotspot button when the two share no Wi-Fi."
                                false -> "Not allowed. For files, the phone's screen and the hotspot button when the phone and the Mac share no Wi-Fi: allow GoobLink in your root manager (KernelSU, Magisk), then tap Check. Only on a rooted phone."
                                null -> "Checking…"
                            },
                            rootOk == true, button = "Check") { checkRoot() }
                    }
                }
            }
        }
    }

    /** The usual playback symbols, drawn here (the icon set that has them is a large library for four shapes). */
    @Composable
    private fun Transport(kind: String, label: String) {
        val color = androidx.compose.material3.LocalContentColor.current
        androidx.compose.foundation.Canvas(
            Modifier.size(22.dp).semantics { contentDescription = label },
        ) {
            val w = size.width; val h = size.height
            fun triangle(left: Float, right: Float) = androidx.compose.ui.graphics.Path().apply {
                moveTo(left, h * 0.14f); lineTo(right, h * 0.5f); lineTo(left, h * 0.86f); close()
            }
            fun bar(x: Float, width: Float) = drawRoundRect(color, androidx.compose.ui.geometry.Offset(x, h * 0.14f),
                androidx.compose.ui.geometry.Size(width, h * 0.72f), androidx.compose.ui.geometry.CornerRadius(width * 0.3f))
            when (kind) {
                // Each sits with its weight on the middle: a triangle's is a third of the way from its flat side.
                "play" -> drawPath(triangle(w * 0.27f, w * 0.96f), color)
                "pause" -> { bar(w * 0.2f, w * 0.22f); bar(w * 0.58f, w * 0.22f) }
                "next" -> { drawPath(triangle(w * 0.14f, w * 0.72f), color); bar(w * 0.74f, w * 0.12f) }
                else -> { drawPath(triangle(w * 0.86f, w * 0.28f), color); bar(w * 0.14f, w * 0.12f) }
            }
        }
    }

    @Composable
    private fun Perm(title: String, why: String, ok: Boolean, button: String = "Allow", action: () -> Unit) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Column(Modifier.weight(1f)) {
                Text(title, style = MaterialTheme.typography.bodyLarge)
                Text(why, style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
            Spacer(Modifier.width(12.dp))
            if (ok) Text("Allowed", style = MaterialTheme.typography.labelLarge, color = Color(0xFF2E9E5B))
            else FilledTonalButton(onClick = action) { Text(button) }
        }
    }

    /** Null until looked at. Asking `su` is the only way to know, and it takes a moment, so it runs off the main thread. */
    private var rootOk by mutableStateOf<Boolean?>(null)

    private fun checkRoot() {
        kotlin.concurrent.thread {
            val ok = DirectLink.hasRoot()
            runOnUiThread { rootOk = ok }
        }
    }
}
