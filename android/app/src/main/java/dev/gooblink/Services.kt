package dev.gooblink

import android.app.Activity
import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.bluetooth.BluetoothAdapter
import android.content.BroadcastReceiver
import android.content.ClipboardManager
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.content.pm.ServiceInfo
import android.media.AudioAttributes
import android.media.AudioManager
import android.media.MediaPlayer
import android.media.RingtoneManager
import android.os.Bundle
import android.os.IBinder
import android.os.VibrationEffect
import android.os.Vibrator
import android.service.quicksettings.TileService
import android.util.Log
import android.widget.Toast

/** Keeps the link to the Mac alive while the app is not on screen. */
class BridgeService : Service() {
    private val bt = object : BroadcastReceiver() {
        override fun onReceive(c: Context?, i: Intent?) {
            when (i?.getIntExtra(BluetoothAdapter.EXTRA_STATE, -1)) {
                BluetoothAdapter.STATE_ON -> Bridge.ensureLink()
                BluetoothAdapter.STATE_TURNING_OFF, BluetoothAdapter.STATE_OFF -> Bridge.bluetoothTurnedOff()
            }
        }
    }

    override fun onBind(intent: Intent?): IBinder? = null

    override fun onCreate() {
        super.onCreate()
        instance = this
        channels(this)
        try {
            startForeground(NOTE_ID, note(), ServiceInfo.FOREGROUND_SERVICE_TYPE_CONNECTED_DEVICE)
        } catch (e: Exception) {
            Log.w("GoobLink", "foreground: $e")
            stopSelf(); return
        }
        registerReceiver(bt, IntentFilter(BluetoothAdapter.ACTION_STATE_CHANGED), Context.RECEIVER_NOT_EXPORTED)
        Bridge.ensureLink()
    }

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        if (intent?.action == ACTION_STOP_RING) Ringer.stop()
        if (intent?.action == ACTION_STOP_FEED) PhoneMedia.stopFeeding()
        if (intent?.action == ACTION_NEXT_FEED) PhoneMedia.skipFed()
        return START_STICKY
    }

    override fun onDestroy() {
        if (instance === this) instance = null
        try { unregisterReceiver(bt) } catch (_: Exception) {}
        super.onDestroy()
    }

    private fun note(): Notification {
        val ui = Bridge.ui
        val text = when {
            !ui.paired -> "Not paired with a Mac yet"
            ui.ready -> "Connected to ${ui.macName.ifEmpty { "your Mac" }}"
            else -> "Waiting for ${ui.macName.ifEmpty { "your Mac" }}"
        }
        val open = PendingIntent.getActivity(this, 0, Intent(this, MainActivity::class.java), PendingIntent.FLAG_IMMUTABLE)
        return Notification.Builder(this, CH_LINK)
            .setSmallIcon(R.drawable.ic_bridge)
            .setContentTitle(text)
            .setContentIntent(open)
            .setOngoing(true)
            .build()
    }

    companion object {
        const val CH_LINK = "link"
        const val CH_FIND = "find"
        const val NOTE_ID = 1
        const val ACTION_STOP_RING = "dev.gooblink.STOP_RING"
        const val ACTION_STOP_FEED = "dev.gooblink.STOP_FEED"
        const val ACTION_NEXT_FEED = "dev.gooblink.NEXT_FEED"
        private var instance: BridgeService? = null

        fun channels(ctx: Context) {
            val nm = ctx.getSystemService(NotificationManager::class.java)
            nm.createNotificationChannel(NotificationChannel(CH_LINK, "Connection", NotificationManager.IMPORTANCE_MIN))
            nm.createNotificationChannel(NotificationChannel(MacMedia.CHANNEL, "Playing on Mac", NotificationManager.IMPORTANCE_LOW))
            nm.createNotificationChannel(NotificationChannel(Transfers.PROGRESS_CHANNEL, "Transfers in progress", NotificationManager.IMPORTANCE_LOW))
            nm.createNotificationChannel(NotificationChannel(Links.CHANNEL, "Pages and files from the Mac", NotificationManager.IMPORTANCE_DEFAULT))
            nm.createNotificationChannel(NotificationChannel(CH_FIND, "Find my phone", NotificationManager.IMPORTANCE_HIGH).apply { setSound(null, null) })
        }

        /** Starts the service if the app may (it may not from the background on some paths; the link works without it, less reliably). */
        fun start(ctx: Context) {
            if (instance != null || !Bridge.hasBluetoothPermission()) return
            try { ctx.startForegroundService(Intent(ctx, BridgeService::class.java)) } catch (e: Exception) { Log.w("GoobLink", "start service: $e") }
        }

        fun refresh() {
            val s = instance ?: return
            try { s.getSystemService(NotificationManager::class.java).notify(NOTE_ID, s.note()) } catch (_: Exception) {}
        }
    }
}

class BootReceiver : BroadcastReceiver() {
    override fun onReceive(ctx: Context, intent: Intent) {
        Bridge.ensureLink()
        BridgeService.start(ctx)
    }
}

/** "Find my phone": rings at full alarm volume, whatever the ringer is set to, until stopped. */
object Ringer {
    private const val NOTE_ID = 2
    private var player: MediaPlayer? = null
    private var savedVolume = -1
    private val timeout = Runnable { stop() }

    fun start() {
        if (player != null) return
        val ctx = Bridge.app
        BridgeService.channels(ctx)
        val am = ctx.getSystemService(AudioManager::class.java)
        savedVolume = am.getStreamVolume(AudioManager.STREAM_ALARM)
        try { am.setStreamVolume(AudioManager.STREAM_ALARM, am.getStreamMaxVolume(AudioManager.STREAM_ALARM), 0) } catch (_: Exception) {}
        val uri = RingtoneManager.getDefaultUri(RingtoneManager.TYPE_ALARM) ?: RingtoneManager.getDefaultUri(RingtoneManager.TYPE_RINGTONE)
        player = try {
            MediaPlayer().apply {
                setAudioAttributes(AudioAttributes.Builder().setUsage(AudioAttributes.USAGE_ALARM).setContentType(AudioAttributes.CONTENT_TYPE_SONIFICATION).build())
                setDataSource(ctx, uri)
                isLooping = true
                prepare(); start()
            }
        } catch (e: Exception) { Log.w("GoobLink", "ring: $e"); null }
        try {
            ctx.getSystemService(Vibrator::class.java)?.vibrate(VibrationEffect.createWaveform(longArrayOf(0, 600, 400), 0),
                AudioAttributes.Builder().setUsage(AudioAttributes.USAGE_ALARM).build())
        } catch (_: Exception) {}
        val stop = PendingIntent.getService(ctx, 1, Intent(ctx, BridgeService::class.java).setAction(BridgeService.ACTION_STOP_RING), PendingIntent.FLAG_IMMUTABLE)
        val n = Notification.Builder(ctx, BridgeService.CH_FIND)
            .setSmallIcon(R.drawable.ic_bridge)
            .setContentTitle("Your Mac is looking for this phone")
            .setContentText("Tap to stop ringing")
            .setContentIntent(stop)
            .addAction(Notification.Action.Builder(null, "Stop", stop).build())
            .setCategory(Notification.CATEGORY_ALARM)
            .setOngoing(true)
            .build()
        try { ctx.getSystemService(NotificationManager::class.java).notify(NOTE_ID, n) } catch (_: Exception) {}
        Bridge.h.postDelayed(timeout, 60_000)
        Bridge.setUi { it.copy(ringing = true) }
        Bridge.send(Bridge.msg("ring_state").put("on", true))
    }

    fun stop() {
        Bridge.h.removeCallbacks(timeout)
        val ctx = Bridge.app
        val was = player != null || Bridge.ui.ringing
        player?.let { try { it.stop() } catch (_: Exception) {}; it.release() }
        player = null
        try { ctx.getSystemService(Vibrator::class.java)?.cancel() } catch (_: Exception) {}
        if (savedVolume >= 0) {
            try { ctx.getSystemService(AudioManager::class.java).setStreamVolume(AudioManager.STREAM_ALARM, savedVolume, 0) } catch (_: Exception) {}
            savedVolume = -1
        }
        ctx.getSystemService(NotificationManager::class.java).cancel(NOTE_ID)
        if (was) {
            Bridge.setUi { it.copy(ringing = false) }
            Bridge.send(Bridge.msg("ring_state").put("on", false))
        }
    }
}

/**
 * Sends text to the Mac's clipboard: shared text ("Send to Mac" in the share sheet), or the phone's clipboard
 * when opened by the tile or the app. Android only lets a focused window read the clipboard, hence an activity.
 */
class ClipActivity : Activity() {
    private var done = false

    companion object { const val ACTION_AUTO = "dev.gooblink.AUTO_CLIP" }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        if (intent?.action == Intent.ACTION_SEND) {
            done = true
            deliver(intent.getCharSequenceExtra(Intent.EXTRA_TEXT))
        }
    }

    override fun onWindowFocusChanged(hasFocus: Boolean) {
        super.onWindowFocusChanged(hasFocus)
        if (!hasFocus || done) return
        done = true
        val clip = getSystemService(ClipboardManager::class.java).primaryClip
        if (intent?.action == ACTION_AUTO) {
            // Opened by the clipboard service after a copy: no message, and the same rules as any automatic copy.
            val sensitive = clip?.description?.extras?.getBoolean("android.content.extra.IS_SENSITIVE") == true
            if (!sensitive && clip != null && clip.itemCount > 0) {
                val item = clip.getItemAt(0)
                val uri = item.uri
                val mime = (0 until clip.description.mimeTypeCount).map { clip.description.getMimeType(it) }.firstOrNull { it.startsWith("image/") }
                // A copied picture goes over as a file (when the two are on one network); anything else as text.
                if (item.text.isNullOrBlank() && uri != null && mime != null) {
                    if (uri.authority != "dev.gooblink.files") Transfers.offer(uri, mime, tag = "clip")
                } else Bridge.sendClipAuto(item.text)
            }
            finish()
            overridePendingTransition(0, 0)
            return
        }
        deliver(clip?.takeIf { it.itemCount > 0 }?.getItemAt(0)?.coerceToText(this))
    }

    private fun deliver(text: CharSequence?) {
        val msg = when {
            !Bridge.ui.ready -> "Your Mac isn't connected"
            text.isNullOrEmpty() -> "Nothing to send"
            Bridge.sendClip(text) -> "Sent to Mac"
            else -> "Couldn't send"
        }
        Toast.makeText(this, msg, Toast.LENGTH_SHORT).show()
        finish()
    }
}

/** Quick Settings tile: phone clipboard → Mac. */
class ClipTile : TileService() {
    override fun onClick() {
        val i = Intent(this, ClipActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        startActivityAndCollapse(PendingIntent.getActivity(this, 0, i, PendingIntent.FLAG_IMMUTABLE))
    }
}

/**
 * Sends what is copied on the phone to the Mac without opening the app.
 *
 * Android only lets the focused app read the clipboard, and tells nobody else that it changed. As an accessibility
 * service this notices a copy from its traces (a tap on Copy or Cut, the system's "copied" preview, a "Copied" toast)
 * and then takes focus for an instant with an invisible window to read it. It reads nothing else from the screen.
 */
class ClipWatcher : android.accessibilityservice.AccessibilityService() {
    private val copyWords by lazy {
        listOf(getString(android.R.string.copy), getString(android.R.string.cut), "copy", "cut").map { it.lowercase() }.distinct()
    }
    private val read = Runnable { readClipboard() }

    override fun onServiceConnected() { running = true; instance = this; Bridge.sendStatus() }
    override fun onDestroy() { running = false; instance = null; Bridge.h.removeCallbacks(read); Bridge.sendStatus(); super.onDestroy() }
    override fun onInterrupt() {}

    override fun onAccessibilityEvent(e: android.view.accessibility.AccessibilityEvent) {
        // Which app is in front (the notification shade doesn't count): PhoneMedia tells a pick in the player from a press of Next by it.
        if (e.eventType == android.view.accessibility.AccessibilityEvent.TYPE_WINDOW_STATE_CHANGED) {
            val p = e.packageName?.toString().orEmpty()
            if (p.isNotEmpty() && p != "com.android.systemui") front = p
        }
        if (!Bridge.ui.ready || !Bridge.store.autoClip || e.isPassword || e.packageName == packageName) return
        val pkg = e.packageName?.toString().orEmpty()
        // Nothing copied in a password manager is sent: neither its own Copy button, nor the system's "Copied"
        // preview that follows (which comes from the system, with the manager still in front).
        if (secretApps.any { pkg.startsWith(it) || front.startsWith(it) }) return
        val text = (e.text.joinToString(" ") + " " + (e.contentDescription ?: "")).trim().lowercase()
        val copied = when (e.eventType) {
            android.view.accessibility.AccessibilityEvent.TYPE_VIEW_CLICKED ->
                text.length < 40 && copyWords.any { text == it || text.startsWith("$it ") }
            android.view.accessibility.AccessibilityEvent.TYPE_NOTIFICATION_STATE_CHANGED -> text.length < 80 && "copied" in text
            android.view.accessibility.AccessibilityEvent.TYPE_WINDOW_STATE_CHANGED, android.view.accessibility.AccessibilityEvent.TYPE_ANNOUNCEMENT ->
                // The system's own "Copied" preview. Its event says nothing about itself, so the window it belongs to is looked at.
                pkg == "com.android.systemui" && (e.className?.toString().orEmpty().contains("clipboard", ignoreCase = true) ||
                    "clipboard" in text || clipboardPreview(e.windowId))
            else -> false
        }
        if (!copied) return
        // What the Mac just put on the clipboard shows the same preview: that isn't a copy made here.
        if (android.os.SystemClock.elapsedRealtime() - Bridge.lastClipAt < 2500) return
        Bridge.h.removeCallbacks(read)
        Bridge.h.postDelayed(read, 250)
    }

    /** Whether that window is the system's clipboard preview: one of its views is named for it. */
    private fun clipboardPreview(windowId: Int): Boolean = try {
        val w = windows.firstOrNull { it.id == windowId }
        val ids = mutableListOf<String>()
        fun walk(n: android.view.accessibility.AccessibilityNodeInfo?, depth: Int) {
            if (n == null || depth > 6 || ids.size > 40) return
            n.viewIdResourceName?.let { ids.add(it.substringAfter("id/")) }
            for (i in 0 until n.childCount) walk(n.getChild(i), depth + 1)
        }
        walk(w?.root, 0)
        ids.any { it.contains("clipboard", ignoreCase = true) }
    } catch (e: Exception) { false }

    /**
     * Switches the phone's ordinary Wi-Fi hotspot on or off the only way an app without special rights can: by
     * opening the hotspot screen in Settings and pressing its switch. `done` gets whether the switch could be
     * found, and the hotspot's name where the screen shows one.
     */
    fun setHotspot(on: Boolean, done: (Boolean, String) -> Unit) {
        try {
            startActivity(Intent("android.settings.TETHER_SETTINGS").addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_NO_ANIMATION))
        } catch (e: Exception) { done(false, ""); return }
        var tries = 0
        fun switchIn(n: android.view.accessibility.AccessibilityNodeInfo?, depth: Int = 0): android.view.accessibility.AccessibilityNodeInfo? {
            if (n == null || depth > 14) return null
            if (n.isCheckable) return n          // the first switch on that screen is the Wi-Fi hotspot's
            for (i in 0 until n.childCount) switchIn(n.getChild(i), depth + 1)?.let { return it }
            return null
        }
        fun texts(n: android.view.accessibility.AccessibilityNodeInfo?, out: MutableList<String>, depth: Int = 0) {
            if (n == null || depth > 14 || out.size > 40) return
            n.text?.toString()?.takeIf { it.isNotBlank() }?.let { out.add(it) }
            for (i in 0 until n.childCount) texts(n.getChild(i), out, depth + 1)
        }
        val look = object : Runnable {
            override fun run() {
                val root = rootInActiveWindow
                val sw = if (root?.packageName?.toString() == "com.android.settings") switchIn(root) else null
                if (sw == null) {
                    if (++tries < 15) Bridge.h.postDelayed(this, 300) else { performGlobalAction(GLOBAL_ACTION_BACK); done(false, "") }
                    return
                }
                if (sw.isChecked != on) {
                    var target: android.view.accessibility.AccessibilityNodeInfo? = sw
                    while (target != null && !target.isClickable) target = target.parent
                    (target ?: sw).performAction(android.view.accessibility.AccessibilityNodeInfo.ACTION_CLICK)
                }
                Bridge.h.postDelayed({
                    // With the hotspot on, the line under "Wi-Fi hotspot" names it on most phones ("<name> is active").
                    val all = mutableListOf<String>().also { texts(rootInActiveWindow, it) }
                    val at = all.indexOfFirst { it.contains("hotspot", ignoreCase = true) && it.length < 30 }
                    val line = all.getOrNull(at + 1).orEmpty()
                    val name = Regex("^(.+?) (is active|is on|active)$", RegexOption.IGNORE_CASE).find(line)?.groupValues?.get(1).orEmpty()
                    performGlobalAction(GLOBAL_ACTION_BACK)
                    done(true, if (on) name else "")
                }, if (on) 3000 else 800)
            }
        }
        Bridge.h.postDelayed(look, 700)
    }

    /**
     * Android shows the clipboard only to the app that has focus, so a see-through activity takes it for a moment
     * and reads (as KDE Connect does). An invisible overlay window was tried first and is never given focus here.
     */
    private fun readClipboard() {
        try {
            startActivity(Intent(this, ClipActivity::class.java).setAction(ClipActivity.ACTION_AUTO)
                .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_NO_ANIMATION or Intent.FLAG_ACTIVITY_NO_USER_ACTION))
        } catch (e: Exception) { Log.w("GoobLink", "clipboard stop-over: $e") }
    }

    companion object {
        var running = false
            private set
        var front = ""
            private set
        /** The running service: unlike the rest of the app it may open a screen while in the background. */
        var instance: ClipWatcher? = null
            private set
        /** Password managers and authenticators: nothing copied in them is sent. */
        val secretApps = listOf(
            "com.x8bit.bitwarden", "com.bitwarden", "com.agilebits.onepassword", "com.onepassword", "com.lastpass", "keepass", "com.kunzisoft.keepass",
            "org.keepassdroid", "com.dashlane", "proton.android.pass", "com.google.android.apps.authenticator2", "com.azure.authenticator",
            "com.authy", "org.shadowice.flocke.andotp", "com.beemdevelopment.aegis", "com.nordpass", "com.enpass", "org.fedorahosted.freeotp",
        )
    }
}
