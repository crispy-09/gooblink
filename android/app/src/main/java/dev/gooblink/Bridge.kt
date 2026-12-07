package dev.gooblink

import android.Manifest
import android.app.Application
import android.content.BroadcastReceiver
import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.content.pm.PackageManager
import android.graphics.Bitmap
import android.graphics.Canvas
import android.media.AudioManager
import android.os.BatteryManager
import android.os.Build
import android.os.Handler
import android.os.Looper
import android.service.notification.NotificationListenerService
import android.util.Base64
import android.util.Log
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import dev.goob.kit.SharedColour
import org.json.JSONArray
import org.json.JSONObject
import java.io.ByteArrayOutputStream
import java.security.KeyPair

class App : Application() {
    override fun onCreate() {
        super.onCreate()
        Bridge.init(this)
    }
}

data class MacMediaState(
    val title: String = "", val artist: String = "", val app: String = "",
    val playing: Boolean = false, val art: Bitmap? = null,
    /** The Mac's players there are to choose from (bundle id to name), and the one chosen ("" = whatever plays). */
    val sessions: List<Pair<String, String>> = emptyList(), val sel: String = "",
)

data class UiState(
    val paired: Boolean = false,
    val linkUp: Boolean = false,
    val ready: Boolean = false,
    val macName: String = "",
    val macBattery: Int = -1,
    val macCharging: Boolean = false,
    val pairing: Boolean = false,
    val pairCode: String? = null,
    val pairConfirmed: Boolean = false,
    val ringing: Boolean = false,
    val macMedia: MacMediaState? = null,
    /** With the Mac out of reach: the song it last said it had ("" = none), and when it was last connected. */
    val macSnap: String = "",
    val macSeen: Long = 0,
)

/** Encrypts small secrets with an AES key held by the Android keystore. */
object KeyBox {
    private const val ALIAS = "gooblink.pairing"

    private fun secret(): javax.crypto.SecretKey? = try {
        val ks = java.security.KeyStore.getInstance("AndroidKeyStore").apply { load(null) }
        (ks.getKey(ALIAS, null) as? javax.crypto.SecretKey) ?: javax.crypto.KeyGenerator.getInstance("AES", "AndroidKeyStore").apply {
            init(android.security.keystore.KeyGenParameterSpec.Builder(ALIAS,
                android.security.keystore.KeyProperties.PURPOSE_ENCRYPT or android.security.keystore.KeyProperties.PURPOSE_DECRYPT)
                .setBlockModes(android.security.keystore.KeyProperties.BLOCK_MODE_GCM)
                .setEncryptionPaddings(android.security.keystore.KeyProperties.ENCRYPTION_PADDING_NONE)
                .setKeySize(256).build())
        }.generateKey()
    } catch (e: Exception) { null }

    /** 12-byte nonce followed by the ciphertext; null when the keystore can't be used. */
    fun seal(plain: ByteArray): ByteArray? = try {
        val c = javax.crypto.Cipher.getInstance("AES/GCM/NoPadding").apply { init(javax.crypto.Cipher.ENCRYPT_MODE, secret() ?: return null) }
        c.iv + c.doFinal(plain)
    } catch (e: Exception) { null }

    fun open(sealed: ByteArray): ByteArray? = try {
        val c = javax.crypto.Cipher.getInstance("AES/GCM/NoPadding")
        c.init(javax.crypto.Cipher.DECRYPT_MODE, secret() ?: return null, javax.crypto.spec.GCMParameterSpec(128, sealed, 0, 12))
        c.doFinal(sealed, 12, sealed.size - 12)
    } catch (e: Exception) { null }
}

class Store(ctx: Context) {
    private val p = ctx.getSharedPreferences("bridge", Context.MODE_PRIVATE)

    /**
     * The pairing key. On disk it is encrypted with a key that lives in the phone's keystore (in its secure
     * hardware where there is one) and never leaves it, so the stored value alone is useless to whoever copies
     * the app's files. A key saved by an earlier version in the clear is wrapped the first time it is read.
     */
    var key: ByteArray?
        get() {
            p.getString("key2", null)?.let { return KeyBox.open(Base64.decode(it, Base64.NO_WRAP)) }
            val old = p.getString("key", null)?.let { Base64.decode(it, Base64.NO_WRAP) } ?: return null
            key = old
            return old
        }
        set(v) {
            val e = p.edit().remove("key")
            val sealed = v?.let { KeyBox.seal(it) }
            when {
                v == null -> e.remove("key2")
                sealed != null -> e.putString("key2", Base64.encodeToString(sealed, Base64.NO_WRAP))
                else -> e.putString("key", Base64.encodeToString(v, Base64.NO_WRAP))      // no keystore to be had: as before
            }
            e.apply()
        }
    var macName: String
        get() = p.getString("macName", "") ?: ""
        set(v) = p.edit().putString("macName", v).apply()
    var blocked: Set<String>
        get() = p.getStringSet("blocked", emptySet()) ?: emptySet()
        set(v) = p.edit().putStringSet("blocked", v).apply()
    var skipSilent: Boolean
        get() = p.getBoolean("skipSilent", true)
        set(v) = p.edit().putBoolean("skipSilent", v).apply()
    var sendNotifs: Boolean
        get() = p.getBoolean("sendNotifs", true)
        set(v) = p.edit().putBoolean("sendNotifs", v).apply()
    var sendMedia: Boolean
        get() = p.getBoolean("sendMedia", true)
        set(v) = p.edit().putBoolean("sendMedia", v).apply()
    /** The player the Mac shows and controls; "" picks whichever is playing. */
    var mediaPkg: String
        get() = p.getString("mediaPkg", "") ?: ""
        set(v) = p.edit().putString("mediaPkg", v).apply()
    /** Copies made on this phone go to the Mac by themselves (the accessibility service has to be on as well). */
    var autoClip: Boolean
        get() = p.getBoolean("autoClip", true)
        set(v) = p.edit().putBoolean("autoClip", v).apply()
    /** Text, links and files shared to GoobLink are shown with Send and Cancel before they go (Share.kt). */
    var askBeforeSharing: Boolean
        get() = p.getBoolean("askBeforeSharing", true)
        set(v) = p.edit().putBoolean("askBeforeSharing", v).apply()
    /** File progress on the Glyph Matrix (Nothing phones). */
    var glyph: Boolean
        get() = p.getBoolean("glyph", true)
        set(v) = p.edit().putBoolean("glyph", v).apply()
    var macMediaOnPhone: Boolean
        get() = p.getBoolean("macMediaOnPhone", true)
        set(v) = p.edit().putBoolean("macMediaOnPhone", v).apply()
    /** The computer's colour (its `theme` message), kept so the app has it before the link is up; null = none. */
    var computerColour: SharedColour?
        get() = SharedColour.parse(p.getString("themeSeed", null), p.getBoolean("themeTint", true))
        set(v) {
            val e = p.edit()
            if (v == null) e.remove("themeSeed").remove("themeTint") else e.putString("themeSeed", v.hex).putBoolean("themeTint", v.tint)
            e.apply()
        }
}

/**
 * The phone's side of the conversation with the Mac: pairing, the encrypted session, and what each message does.
 * Everything here runs on the main thread.
 */
object Bridge : BleLink.Callback {
    private const val TAG = "GoobLink"
    private const val PAIR_WINDOW_MS = 120_000L

    lateinit var app: Context
        private set
    lateinit var store: Store
        private set
    val h = Handler(Looper.getMainLooper())

    var ui by mutableStateOf(UiState())
        private set
    /** The computer's colour as last told (null: it has none, or never said); the screens redraw when it changes. */
    var computerColour by mutableStateOf<SharedColour?>(null)
        private set
    var listener: NotifListener? = null

    private var link: BleLink? = null
    private var sealIn: Sealer? = null
    private var sealOut: Sealer? = null
    private var authed = false

    private class Pairing(val commit: ByteArray, val kp: KeyPair) {
        var key: ByteArray? = null
        var localOk = false
        var remoteOk = false
    }
    private var pair: Pairing? = null
    private var pairUntil = 0L
    private val pairTimeout = Runnable { cancelPairing() }

    /** The Mac pings every 10 s; a session that has been silent this long is dead even if the radio link is up. */
    private var lastHeard = 0L
    private val watchdog = object : Runnable {
        override fun run() {
            // A file crossing over the Bluetooth data channel holds the Mac's messages up: that isn't silence.
            if (BtChannel.busy) lastHeard = android.os.SystemClock.elapsedRealtime()
            if (authed && android.os.SystemClock.elapsedRealtime() - lastHeard > 40_000) {
                Log.w(TAG, "Mac went silent")
                link?.drop()
            }
            h.postDelayed(this, 10_000)
        }
    }

    fun init(ctx: Context) {
        app = ctx.applicationContext
        store = Store(app)
        ui = UiState(paired = store.key != null, macName = store.macName)
        computerColour = store.computerColour
        app.registerReceiver(object : BroadcastReceiver() {
            override fun onReceive(c: Context?, i: Intent?) { sendStatus() }
        }, IntentFilter(Intent.ACTION_BATTERY_CHANGED).apply {
            addAction(Intent.ACTION_SCREEN_ON); addAction(Intent.ACTION_SCREEN_OFF)
        }, Context.RECEIVER_NOT_EXPORTED)
        h.postDelayed(watchdog, 10_000)
    }

    fun setUi(f: (UiState) -> UiState) {
        val before = ui
        ui = f(ui)
        if (before.ready != ui.ready || before.linkUp != ui.linkUp || before.paired != ui.paired) BridgeService.refresh()
    }

    // ---- link ----

    fun hasBluetoothPermission(): Boolean =
        app.checkSelfPermission(Manifest.permission.BLUETOOTH_CONNECT) == PackageManager.PERMISSION_GRANTED &&
            app.checkSelfPermission(Manifest.permission.BLUETOOTH_ADVERTISE) == PackageManager.PERMISSION_GRANTED

    /** Starts advertising if it can (permission granted, Bluetooth on). Safe to call again. */
    fun ensureLink() {
        if (!hasBluetoothPermission()) return
        val l = link ?: BleLink(app, h, this).also { link = it }
        if (!l.running && !l.start()) Log.i(TAG, "Bluetooth is off or unavailable")
    }

    fun bluetoothTurnedOff() { link?.stop() }

    /** A file is about to cross over Bluetooth (or has): ask for a faster link meanwhile. */
    fun fastLink(on: Boolean) { link?.fast(on) }

    override fun linkIsTrusted() = authed

    override fun onLinkUp() { setUi { it.copy(linkUp = true) } }

    override fun onLinkDown() {
        sealIn = null; sealOut = null; authed = false
        lastStatus = ""
        if (pair != null) { pair = null; setUi { it.copy(pairCode = null, pairConfirmed = false) } }
        MacMedia.clear()
        unmuteRinger()
        listener?.quiet(false)
        val wasReady = ui.ready
        setUi { it.copy(linkUp = false, ready = false, macBattery = -1, macSeen = if (wasReady) System.currentTimeMillis() else it.macSeen) }
    }

    private fun raw(type: Int, body: ByteArray) { link?.send(Proto.frame(type, body)) }

    /** Sends one message to the Mac; dropped when there is no session. */
    fun send(msg: JSONObject) {
        if (!ui.ready) return
        sealed(msg)
    }

    private fun sealed(msg: JSONObject) {
        val s = sealOut ?: return
        raw(Proto.DATA, s.seal(msg.toString().toByteArray()))
    }

    fun msg(t: String) = JSONObject().put("t", t)

    override fun onFrame(type: Int, body: ByteArray) {
        lastHeard = android.os.SystemClock.elapsedRealtime()
        when (type) {
            Proto.PAIR_COMMIT -> {
                if (!ui.pairing || body.size != 32) { raw(Proto.ERR, byteArrayOf(Proto.ERR_NOT_PAIRING.toByte())); return }
                val p = Pairing(body, Crypto.newKeyPair())
                pair = p
                setUi { it.copy(pairCode = null, pairConfirmed = false) }
                raw(Proto.PAIR_KEY, Crypto.publicBytes(p.kp))
            }
            Proto.PAIR_REVEAL -> {
                val p = pair ?: return
                if (p.key != null) return
                // The Mac had to commit to its key before seeing ours, so nobody in the middle can pick keys to make the codes match.
                val shared = try {
                    require(Crypto.sha256(body).contentEquals(p.commit))
                    Crypto.ecdh(p.kp, body)
                } catch (e: Exception) { pair = null; link?.drop(); return }
                val mine = Crypto.publicBytes(p.kp)
                p.key = Crypto.longTermKey(shared, body, mine)
                val code = Crypto.pairCode(shared, body, mine)
                setUi { it.copy(pairCode = code) }
            }
            Proto.HELLO -> {
                if (body.size != 16) return
                val key = pair?.key ?: store.key
                if (key == null) { raw(Proto.ERR, byteArrayOf(Proto.ERR_NOT_PAIRED.toByte())); return }
                val nonce = Crypto.random(16)
                val (m2p, p2m) = Crypto.sessionKeys(key, body, nonce)
                sealIn = Sealer(m2p); sealOut = Sealer(p2m); authed = false
                if (ui.ready) setUi { it.copy(ready = false) }
                raw(Proto.HELLO_ACK, nonce)
            }
            Proto.DATA -> {
                val s = sealIn ?: return
                val m = try { JSONObject(String(s.open(body))) } catch (e: Exception) {
                    sealIn = null; sealOut = null; authed = false
                    setUi { it.copy(ready = false) }
                    raw(Proto.ERR, byteArrayOf(Proto.ERR_BAD_KEY.toByte()))
                    return
                }
                val pending = pair?.key != null
                if (!authed) {
                    authed = true
                    if (!pending) sessionReady()
                }
                if (pending) {
                    if (m.optString("t") == "pair_ok") { pair?.remoteOk = true; finishPairing() }
                    return
                }
                try { handle(m) } catch (e: Exception) { Log.w(TAG, "message ${m.optString("t")}: $e") }
            }
        }
    }

    // ---- pairing ----

    fun startPairing() {
        ensureLink()
        pair = null
        pairUntil = System.currentTimeMillis() + PAIR_WINDOW_MS
        h.removeCallbacks(pairTimeout); h.postDelayed(pairTimeout, PAIR_WINDOW_MS)
        setUi { it.copy(pairing = true, pairCode = null, pairConfirmed = false) }
    }

    /** The user says the code on this screen is the one on the Mac. */
    fun confirmPairing() {
        val p = pair ?: return
        if (p.key == null) return
        p.localOk = true
        setUi { it.copy(pairConfirmed = true) }
        sealed(msg("pair_ok"))
        finishPairing()
    }

    private fun finishPairing() {
        val p = pair ?: return
        val key = p.key ?: return
        if (!p.localOk || !p.remoteOk) return
        store.key = key
        pair = null
        h.removeCallbacks(pairTimeout)
        setUi { it.copy(paired = true, pairing = false, pairCode = null, pairConfirmed = false) }
        if (authed) sessionReady()
    }

    fun cancelPairing() {
        h.removeCallbacks(pairTimeout)
        val had = pair != null
        pair = null
        setUi { it.copy(pairing = false, pairCode = null, pairConfirmed = false) }
        if (had) link?.drop()
    }

    fun forgetMac() {
        store.key = null; store.macName = ""
        themeFromComputer("", true) // a forgotten computer's colour goes with it
        setUi { it.copy(paired = false, macName = "") }
        link?.drop()
    }

    // ---- session ----

    private fun sessionReady() {
        setUi { it.copy(ready = true) }
        lastStatus = ""
        val name = try { android.provider.Settings.Global.getString(app.contentResolver, "device_name") } catch (e: Exception) { null }
        // Some phones leave the name unset, as the literal "Unknown Device".
        val fallback = Build.MANUFACTURER.orEmpty().replaceFirstChar { it.uppercase() }.let { if (it.isBlank()) "Phone" else "$it Phone" }
        send(msg("hi").put("name", name?.takeIf { it.isNotBlank() && !it.equals("Unknown Device", true) } ?: fallback).put("v", 1))
        sendStatus()
        listener?.sendAll()
        PhoneMedia.resend()
        sendWaitingClip()
    }

    /** The computer's suite colour: `seed` "" (or anything not `#rrggbb`) means it has none to share. */
    fun themeFromComputer(seed: String, tint: Boolean) {
        val c = SharedColour.parse(seed, tint)
        if (c == computerColour) return
        computerColour = c
        store.computerColour = c
    }

    private fun handle(m: JSONObject) {
        when (m.optString("t")) {
            "ping" -> send(msg("pong"))
            "hi" -> {
                val name = m.optString("name")
                store.macName = name
                setUi { it.copy(macName = name) }
            }
            "theme" -> themeFromComputer(m.optString("seed"), m.optBoolean("tint", true))
            "status" -> setUi { it.copy(macBattery = m.optInt("battery", -1), macCharging = m.optBoolean("charging")) }
            "cfg" -> {
                m.optJSONArray("blocked")?.let { a -> store.blocked = (0 until a.length()).map { a.getString(it) }.toSet() }
                if (m.has("skipSilent")) store.skipSilent = m.getBoolean("skipSilent")
                if (m.has("notifs")) store.sendNotifs = m.getBoolean("notifs")
                if (m.has("media")) { store.sendMedia = m.getBoolean("media"); PhoneMedia.resend() }
            }
            "notif_dismiss" -> listener?.dismiss(m.getString("key"))
            "notif_reply" -> listener?.reply(m.getString("key"), m.getString("text"))
            "notif_action" -> listener?.act(m.getString("key"), m.getInt("i"))
            "notif_open" -> listener?.open(m.getString("key"))
            "shot_req" -> Screenshot.take()
            "quiet" -> listener?.quiet(m.optBoolean("on"))
            // The Mac was locked by the person at it: this screen too. Through the accessibility service, or with root.
            "lock" -> ClipWatcher.instance?.performGlobalAction(android.accessibilityservice.AccessibilityService.GLOBAL_ACTION_LOCK_SCREEN)
                ?: kotlin.concurrent.thread { DirectLink.su("input keyevent 223") }
            "mcmd" -> PhoneMedia.command(m)
            "media" -> MacMedia.update(m)
            "art" -> MacMedia.art(m.optString("hash"), Base64.decode(m.optString("d"), Base64.NO_WRAP))
            "art_req" -> PhoneMedia.sendArt(m.optString("hash"))
            "clip" -> {
                val text = m.getString("text")
                val now = android.os.SystemClock.elapsedRealtime()
                // A copy that waited on the Mac for the connection loses to one made here since (the newer one wins).
                val older = m.optLong("age") > 0 && localCopyAt > 0 && now - localCopyAt < m.optLong("age")
                if (text.isNotBlank() && !older) {
                    lastClipFromMac = text
                    lastClipAt = now
                    pendingClip = null
                    val cm = app.getSystemService(ClipboardManager::class.java)
                    cm.setPrimaryClip(ClipData.newPlainText("Mac", text))
                }
            }
            "handoff_req" -> handoff("mac", asked = true)
            // The signal is getting weak: the Mac keeps this for carrying on there once the phone has gone.
            // The rest of the computer's queue for a hand-over, after the song (PROTOCOL.md).
            "mqueue" -> PhoneMedia.moreQueue(m)
            "queue_req" -> PhoneMedia.upcoming().let { q -> send(msg("queue").put("queue", q ?: org.json.JSONArray()).put("exposed", q != null)) }
            "link" -> Links.show(m.optString("url"))
            "file_offer" -> Transfers.receive(m)
            "file_go" -> Transfers.go(m)
            "file_refused" -> Transfers.refused(m)
            "file_cancel" -> Transfers.cancelled(m)
            "softap" -> DirectLink.command(m)
            "mac_snap" -> MacSnap.got(m)
            "adb_info" -> DirectLink.adbInfo(m.optBoolean("open"))
            "dial" -> Asks.dial(m.optString("number"))
            "photo_req" -> Asks.photo(m.optString("id"))
            "ring" -> if (m.optBoolean("on", true)) Ringer.start() else Ringer.stop()
            "call_cmd" -> if (m.optString("cmd") == "silence") muteRinger()
            "dnd" -> {
                val f = if (m.getBoolean("on")) NotificationListenerService.INTERRUPTION_FILTER_PRIORITY
                else NotificationListenerService.INTERRUPTION_FILTER_ALL
                listener?.requestInterruptionFilter(f)
            }
            "icon_req" -> sendIcon(m.getString("pkg"))
            "apps_req" -> sendApps()
        }
    }

    // ---- small features ----

    private var lastStatus = ""

    /** Battery and Do Not Disturb; sent when either changes. */
    fun sendStatus() {
        if (!ui.ready) return
        val b = app.registerReceiver(null, IntentFilter(Intent.ACTION_BATTERY_CHANGED))
        val level = b?.getIntExtra(BatteryManager.EXTRA_LEVEL, -1) ?: -1
        val scale = b?.getIntExtra(BatteryManager.EXTRA_SCALE, 100) ?: 100
        val st = b?.getIntExtra(BatteryManager.EXTRA_STATUS, -1) ?: -1
        val charging = st == BatteryManager.BATTERY_STATUS_CHARGING || st == BatteryManager.BATTERY_STATUS_FULL
        val filter = try { listener?.currentInterruptionFilter } catch (e: Exception) { null }
        val m = msg("status")
            .put("battery", if (level < 0 || scale <= 0) -1 else level * 100 / scale)
            .put("charging", charging)
            .put("dnd", filter != null && filter != NotificationListenerService.INTERRUPTION_FILTER_ALL && filter != 0)
            .put("listener", listener != null)
            .put("awake", app.getSystemService(android.os.PowerManager::class.java).isInteractive)
            .put("autoClip", ClipWatcher.running && store.autoClip)
        val s = m.toString()
        if (s == lastStatus) return
        lastStatus = s
        send(m)
    }

    private var ringerMuted = false

    private fun muteRinger() {
        try {
            app.getSystemService(AudioManager::class.java).adjustStreamVolume(AudioManager.STREAM_RING, AudioManager.ADJUST_MUTE, 0)
            ringerMuted = true
        } catch (e: Exception) { Log.w(TAG, "silence: $e") }
    }

    /** Called when the call that was silenced is over. */
    fun unmuteRinger() {
        if (!ringerMuted) return
        ringerMuted = false
        try {
            app.getSystemService(AudioManager::class.java).adjustStreamVolume(AudioManager.STREAM_RING, AudioManager.ADJUST_UNMUTE, 0)
        } catch (e: Exception) { Log.w(TAG, "unsilence: $e") }
    }

    private fun sendIcon(pkg: String) {
        val png = try {
            val d = app.packageManager.getApplicationIcon(pkg)
            val bmp = Bitmap.createBitmap(96, 96, Bitmap.Config.ARGB_8888)
            d.setBounds(0, 0, 96, 96); d.draw(Canvas(bmp))
            ByteArrayOutputStream().also { bmp.compress(Bitmap.CompressFormat.PNG, 100, it) }.toByteArray()
        } catch (e: Exception) { ByteArray(0) }
        send(msg("icon").put("pkg", pkg).put("d", Base64.encodeToString(png, Base64.NO_WRAP)))
    }

    private fun sendApps() {
        val pm = app.packageManager
        val launch = Intent(Intent.ACTION_MAIN).addCategory(Intent.CATEGORY_LAUNCHER)
        val list = JSONArray()
        pm.queryIntentActivities(launch, 0)
            .map { it.activityInfo.packageName to it.loadLabel(pm).toString() }
            .filter { it.first != app.packageName }
            .distinctBy { it.first }
            .sortedBy { it.second.lowercase() }
            .forEach { list.put(JSONObject().put("pkg", it.first).put("name", it.second)) }
        send(msg("apps").put("list", list))
    }

    /** What the Mac last put on this clipboard, and when: it must not be sent straight back. */
    var lastClipFromMac = ""
        private set
    var lastClipAt = 0L
        private set
    private var lastClipSent = ""

    /** A picture the Mac copied, now a file of this app's: onto the clipboard, for other apps to paste. */
    fun clipImageFromMac(uri: android.net.Uri) {
        lastClipFromMac = "\u0000image"
        lastClipAt = android.os.SystemClock.elapsedRealtime()
        pendingClip = null
        try {
            app.getSystemService(ClipboardManager::class.java).setPrimaryClip(ClipData.newUri(app.contentResolver, "Picture from Mac", uri))
        } catch (e: Exception) { android.util.Log.w("GoobLink", "clipboard picture: $e") }
    }

    /** When a copy was last noticed on this phone, and one that couldn't be sent because the Mac was away. */
    private var localCopyAt = 0L
    private var pendingClip: String? = null

    fun sendClip(text: CharSequence?, age: Long = 0): Boolean {
        if (!ui.ready || text.isNullOrEmpty()) return false
        lastClipSent = text.toString()
        pendingClip = null
        send(msg("clip").put("text", text.toString().take(32_000)).put("age", age))
        return true
    }

    /** A copy noticed in the background: sent unless it is what the Mac just sent, or what was sent last. */
    fun sendClipAuto(text: CharSequence?) {
        val s = text?.toString() ?: return
        if (s.isBlank() || s.length > 32_000 || s == lastClipFromMac || s == lastClipSent) return
        localCopyAt = android.os.SystemClock.elapsedRealtime()
        // Away from the Mac the newest copy waits, and goes over when the connection is back.
        if (!ui.ready) { pendingClip = s; return }
        sendClip(s)
    }

    /** The Mac is back: hand over a copy made meanwhile, if it is recent. */
    private fun sendWaitingClip() {
        val s = pendingClip ?: return
        pendingClip = null
        val age = android.os.SystemClock.elapsedRealtime() - localCopyAt
        if (age < 10 * 60_000 && s != lastClipFromMac) sendClip(s, age.coerceAtLeast(1))
    }

    /**
     * The music moves: "phone" brings the Mac's here; "mac" sends the phone's there, with what its player has up next
     * (players show their queue to other apps only if they choose to).
     */
    fun handoff(to: String, asked: Boolean = false) {
        val m = msg("handoff").put("to", to).put("req", asked)
        if (to == "mac") {
            val q = PhoneMedia.upcoming()
            m.put("queue", q ?: org.json.JSONArray()).put("exposed", q != null)
        }
        send(m)
    }


    fun lockMac() = send(msg("lock_mac"))

    fun appLabel(pkg: String): String = try {
        val pm = app.packageManager
        pm.getApplicationLabel(pm.getApplicationInfo(pkg, 0)).toString()
    } catch (e: Exception) { pkg }
}
