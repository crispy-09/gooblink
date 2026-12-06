package dev.gooblink

import android.app.Activity
import android.app.Notification
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.ContentValues
import android.content.Intent
import android.net.Uri
import android.os.Bundle
import android.provider.MediaStore
import android.provider.OpenableColumns
import android.util.Base64
import android.util.Log
import android.widget.Toast
import org.json.JSONObject
import java.io.DataInputStream
import java.io.DataOutputStream
import java.net.InetSocketAddress
import java.net.Socket
import java.util.UUID
import java.util.concurrent.TimeUnit
import kotlin.concurrent.thread

/**
 * A page the Mac sent opens in this phone's default browser. A background app may open a screen only in a few
 * cases (the clipboard accessibility service being on is one); otherwise, and with the screen locked, it arrives
 * as a notification to tap.
 */
object Links {
    const val CHANNEL = "from_mac"
    private var next = 100

    fun show(url: String) {
        val uri = try { Uri.parse(url) } catch (e: Exception) { return }
        if (uri.scheme != "http" && uri.scheme != "https") return
        val ctx = Bridge.app
        val watcher = ClipWatcher.instance
        val locked = ctx.getSystemService(android.app.KeyguardManager::class.java).isKeyguardLocked
        if (watcher != null && !locked) {
            try {
                watcher.startActivity(Intent(Intent.ACTION_VIEW, uri).addCategory(Intent.CATEGORY_BROWSABLE).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
                return
            } catch (e: Exception) { Log.w("GoobLink", "open page: $e") }
        }
        BridgeService.channels(ctx)
        val open = PendingIntent.getActivity(ctx, next, Intent(Intent.ACTION_VIEW, uri).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK),
            PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)
        val n = Notification.Builder(ctx, CHANNEL)
            .setSmallIcon(R.drawable.ic_bridge)
            .setContentTitle("${uri.host ?: "A page"} from ${Bridge.ui.macName.ifEmpty { "your Mac" }}")
            .setContentText(url)
            .setContentIntent(open)
            .setAutoCancel(true)
            .build()
        try { ctx.getSystemService(NotificationManager::class.java).notify(next++, n) } catch (_: SecurityException) {}
    }

    /** The first web address in a piece of shared text (browsers share "Title\nhttps://…"). */
/** A YouTube video shared while it plays here opens on the Mac where it was, and stops here. */
    fun atYouTubePosition(url: String): String {
        val u = try { Uri.parse(url) } catch (_: Exception) { return url }
        val host = u.host?.lowercase() ?: return url
        if (host != "youtu.be" && host != "youtube.com" && !host.endsWith(".youtube.com")) return url
        if (u.getQueryParameter("t") != null) return url
        val ms = PhoneMedia.leaveYouTube() ?: return url
        return if (ms < 5000) url else u.buildUpon().appendQueryParameter("t", "${ms / 1000}s").build().toString()
    }

        fun firstUrl(text: CharSequence?): String? =
        Regex("https?://[^\\s<>\"']+").find(text ?: "")?.value?.trimEnd('.', ',', ')', ';')
}

/** "Open on Mac" in the share sheet. */
class OpenOnMacActivity : Activity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        val url = Links.firstUrl(intent?.getCharSequenceExtra(Intent.EXTRA_TEXT)) ?: intent?.dataString?.takeIf { it.startsWith("http") }
        val msg = when {
            !Bridge.ui.ready -> "Your Mac isn't connected"
            url == null -> "No web address in that"
            else -> { Bridge.send(Bridge.msg("open").put("url", Links.atYouTubePosition(url))); "Opening on Mac" }
        }
        Toast.makeText(this, msg, Toast.LENGTH_SHORT).show()
        finish()
    }
}

/** "Send File to Mac" in the share sheet, for one file or several. */
class SendFileActivity : Activity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        val uris = when (intent?.action) {
            Intent.ACTION_SEND -> listOfNotNull(intent.getParcelableExtra(Intent.EXTRA_STREAM, Uri::class.java))
            Intent.ACTION_SEND_MULTIPLE -> intent.getParcelableArrayListExtra(Intent.EXTRA_STREAM, Uri::class.java).orEmpty()
            else -> emptyList()
        }
        val msg = when {
            !Bridge.ui.ready -> "Your Mac isn't connected"
            uris.isEmpty() -> "Nothing to send"
            else -> { uris.forEach { Transfers.offer(it, intent.type) }; if (uris.size == 1) "Sending to Mac" else "Sending ${uris.size} files to Mac" }
        }
        Toast.makeText(this, msg, Toast.LENGTH_SHORT).show()
        finish()
    }
}

/**
 * Files go over Wi-Fi: the Mac listens, this phone connects, and each file is encrypted with a key the Mac sent
 * over the Bluetooth link. A file is cut into pieces, each sealed and sent with its length; an empty piece ends it.
 */
object Transfers {
    private const val CHUNK = 64 * 1024
    private val outgoing = HashMap<String, Pair<Uri, String>>()     // id → (file, name)
    private var noteId = 200

    private fun note(text: String, open: Uri? = null, mime: String? = null) {
        val ctx = Bridge.app
        BridgeService.channels(ctx)
        val b = Notification.Builder(ctx, Links.CHANNEL).setSmallIcon(R.drawable.ic_bridge)
            .setContentTitle(text).setAutoCancel(true)
        if (open != null) b.setContentIntent(PendingIntent.getActivity(ctx, noteId,
            Intent(Intent.ACTION_VIEW).setDataAndType(open, mime ?: "*/*").addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION or Intent.FLAG_ACTIVITY_NEW_TASK),
            PendingIntent.FLAG_IMMUTABLE))
        try { ctx.getSystemService(NotificationManager::class.java).notify(noteId++, b.build()) } catch (_: SecurityException) {}
    }

    const val PROGRESS_CHANNEL = "transfers"

    /**
     * A notification that follows one file as it crosses: a bar, how far along, and from the speed so far about
     * how long is left. Silent, and gone the moment the file is through (what happened is said separately).
     */
    private class Progress(private val title: String, private val total: Long) {
        private val id = synchronized(Transfers) { noteId++ }
        private val began = android.os.SystemClock.elapsedRealtime()
        private var last = 0L
        init { BridgeService.channels(Bridge.app) }

        fun at(done: Long) {
            val now = android.os.SystemClock.elapsedRealtime()
            if (total <= 0 || now - last < 500) return
            last = now
            val elapsed = (now - began) / 1000.0
            val pct = (100 * done / total).toInt().coerceIn(0, 100)
            val left = if (elapsed > 1 && done > 0) Math.ceil((total - done) / (done / elapsed)).toInt() else -1
            val words = when {
                left < 0 -> "starting…"
                left < 5 -> "a few seconds left"
                left < 90 -> "about ${Math.round(left / 5.0) * 5} seconds left"
                else -> "about ${Math.round(left / 60.0)} minutes left"
            }
            val ctx = Bridge.app
            val n = Notification.Builder(ctx, PROGRESS_CHANNEL).setSmallIcon(R.drawable.ic_bridge)
                .setContentTitle(title).setContentText("$pct% · $words")
                .setProgress(100, pct, false).setOngoing(true).setOnlyAlertOnce(true).build()
            try { ctx.getSystemService(NotificationManager::class.java).notify(id, n) } catch (_: SecurityException) {}
            GlyphProgress.show(done.toFloat() / total)
        }

        fun end() {
            try { Bridge.app.getSystemService(NotificationManager::class.java).cancel(id) } catch (_: Exception) {}
            GlyphProgress.end()
        }
    }

    /** What a file travels over: a TCP connection on Wi-Fi, or a Bluetooth data channel. */
    class Conn(val inp: java.io.InputStream, val out: java.io.OutputStream, private val closer: () -> Unit, val overBluetooth: Boolean) {
        fun close() { try { closer() } catch (_: Exception) {} }
    }

    /**
     * Above this a picture goes by Wi-Fi even when Bluetooth was chosen. With the faster rhythm asked for during a
     * transfer (see `BleLink.fast`) the channel carries about 55 KB a second between these two devices, against
     * about 20 seconds to set up a direct link: one and a half megabytes is roughly where the two meet.
     */
    private const val BLUETOOTH_LIMIT = 1536L * 1024

    private fun overWifi(m: JSONObject): Conn? {
        val ips = m.optJSONArray("ips")
        val port = m.optInt("port")
        // Over a direct link that has only just come up the first knock often goes unanswered (the two are still
        // finding each other on the new network): there it is tried a few times before giving up.
        val rounds = if (m.optBoolean("direct")) 4 else 1
        repeat(rounds) { round ->
            for (i in 0 until (ips?.length() ?: 0)) {
                try {
                    val s = Socket()
                    s.connect(InetSocketAddress(ips!!.getString(i), port), if (rounds > 1) 2500 else 1500)
                    s.soTimeout = 30_000
                    return Conn(s.getInputStream(), s.getOutputStream(), { s.close() }, false)
                } catch (_: Exception) {}
            }
            if (round < rounds - 1) Thread.sleep(1000)
        }
        return null
    }

    private fun overBluetooth(id: String): Conn? {
        Bridge.fastLink(true)
        val b = BtChannel.await(id) ?: run { Bridge.fastLink(false); return null }
        BtChannel.busy = true
        val began = android.os.SystemClock.elapsedRealtime()
        Log.d("GoobLink", "data channel open: packets of ${b.maxTransmitPacketSize} out, ${b.maxReceivePacketSize} in")
        return Conn(b.inputStream, b.outputStream, {
            Thread.sleep(300); b.close(); BtChannel.busy = false; Bridge.fastLink(false)
            Log.d("GoobLink", "data channel closed after ${android.os.SystemClock.elapsedRealtime() - began} ms")
        }, true)
    }

    /**
     * A way to the Mac for one file. The Mac says which (`via`): pictures go over Bluetooth when that is what the
     * user chose there, with Wi-Fi as the way out if the channel can't be had; everything else goes over Wi-Fi,
     * and failing that the Mac is told, so it can make a direct link.
     */
    private fun connect(m: JSONObject, id: String, size: Long): Conn? {
        // "only": the Mac wants nothing but Bluetooth, whatever the size and however long it takes.
        if (m.optString("via") == "bluetooth" && m.optBoolean("only")) return overBluetooth(id)
        if (m.optString("via") == "bluetooth" && size <= BLUETOOTH_LIMIT) overBluetooth(id)?.let { return it }
        return overWifi(m)
    }

    // phone → Mac

    fun offer(uri: Uri, type: String?, tag: String? = null) {
        val ctx = Bridge.app
        var name = "From phone"; var size = -1L
        try {
            ctx.contentResolver.query(uri, arrayOf(OpenableColumns.DISPLAY_NAME, OpenableColumns.SIZE), null, null, null)?.use {
                if (it.moveToFirst()) { name = it.getString(0) ?: name; size = if (it.isNull(1)) -1 else it.getLong(1) }
            }
        } catch (_: Exception) { uri.lastPathSegment?.let { name = it.substringAfterLast('/') } }
        // The grant to read the file ends with the share sheet's activity, so the file is kept open through a copy of the grant.
        try { ctx.grantUriPermission(ctx.packageName, uri, Intent.FLAG_GRANT_READ_URI_PERMISSION) } catch (_: Exception) {}
        val id = UUID.randomUUID().toString().uppercase()
        val held = try { ctx.contentResolver.openFileDescriptor(uri, "r") } catch (e: Exception) { null }
        if (held == null) { note("Couldn't read $name"); return }
        // Not every app that shares a file says how big it is; the open file does.
        if (size < 0) size = try { held.statSize } catch (e: Exception) { -1 }
        synchronized(outgoing) { outgoing[id] = uri to name; fds[id] = held }
        val req = Bridge.msg("file_req").put("id", id).put("name", name).put("size", size).put("mime", type ?: ctx.contentResolver.getType(uri).orEmpty())
        if (tag != null) { req.put("tag", tag); quiet.add(id); if (tag != "clip") takenForMac.add(id) }
        Bridge.send(req)
        // The Mac answers at once when it is there to answer; a file it never asks for isn't held open for ever.
        Bridge.h.postDelayed({ if (synchronized(outgoing) { id in outgoing && id !in started }) drop(id, "Your Mac didn't take $name") }, 60_000)
    }
    private val fds = HashMap<String, android.os.ParcelFileDescriptor>()
    /** Files that are part of something else (a photo the Mac asked for): no "sent" notification of their own. */
    private val quiet: MutableSet<String> = java.util.concurrent.ConcurrentHashMap.newKeySet()

    private val started = HashSet<String>()
    private val trying = HashSet<String>()
    /** Photos taken only because the Mac asked: not kept on the phone once they have arrived there. */
    private val takenForMac: MutableSet<String> = java.util.concurrent.ConcurrentHashMap.newKeySet()

    private fun drop(id: String, why: String) {
        synchronized(outgoing) { outgoing.remove(id); started.remove(id); fds.remove(id)?.let { try { it.close() } catch (_: Exception) {} } }
        quiet.remove(id)
        note(why)
    }

    /** The Mac won't take a file this phone offered (receiving is switched off there). */
    fun refused(m: JSONObject) {
        val id = m.optString("id")
        val name = synchronized(outgoing) { outgoing[id]?.second } ?: return
        if (m.optBoolean("quiet")) { quiet.add(id); synchronized(outgoing) { outgoing.remove(id); fds.remove(id)?.let { try { it.close() } catch (_: Exception) {} } }; return }
        drop(id, "$name wasn't sent: ${m.optString("why", "your Mac refused it")}")
    }

    /** The Mac is ready for a file this phone offered. */
    fun go(m: JSONObject) {
        val id = m.optString("id")
        // One attempt at a time for a file: a second "go" while the first is still trying would only race it.
        synchronized(outgoing) { if (id in trying) return; trying.add(id); started.add(id) }
        val name = synchronized(outgoing) { outgoing[id]?.second } ?: return
        val fd = synchronized(outgoing) { fds[id] } ?: return
        thread {
            val s = connect(m, id, try { fd.statSize } catch (e: Exception) { -1 })
            if (s == null) { synchronized(outgoing) { trying.remove(id) }; Bridge.h.post { Bridge.send(Bridge.msg("net_fail").put("id", id)) }; return@thread }
            var ok = false
            try {
                DirectLink.busy(true)
                val sealer = Sealer(Base64.decode(m.optString("key"), Base64.DEFAULT))
                val out = DataOutputStream(s.out.buffered(CHUNK + 64))
                out.write("PUT $id\n".toByteArray())
                val progress = Progress("Sending $name to your Mac", try { fd.statSize } catch (e: Exception) { -1 })
                try {
                    android.os.ParcelFileDescriptor.AutoCloseInputStream(android.os.ParcelFileDescriptor.dup(fd.fileDescriptor)).use { input ->
                        // Smaller pieces over Bluetooth, so the bar moves more than once a second.
                        val buf = ByteArray(if (s.overBluetooth) 16 * 1024 else CHUNK)
                        var sent = 0L
                        while (true) {
                            val n = input.read(buf)
                            val sealed = sealer.seal(if (n <= 0) ByteArray(0) else buf.copyOf(n))
                            out.writeInt(sealed.size); out.write(sealed)
                            if (n <= 0) break
                            out.flush()
                            sent += n
                            progress.at(sent)
                        }
                    }
                } finally { progress.end() }
                out.flush()
                ok = s.inp.read() == 1          // the Mac has it all
            } catch (e: Exception) { Log.w("GoobLink", "send file: $e") } finally {
                s.close()
                DirectLink.busy(false)
            }
            synchronized(outgoing) { trying.remove(id) }
            val uri = synchronized(outgoing) { outgoing[id]?.first }
            synchronized(outgoing) { outgoing.remove(id); started.remove(id); fds.remove(id)?.let { try { it.close() } catch (_: Exception) {} } }
            if (takenForMac.remove(id) && ok && uri != null) try { Bridge.app.contentResolver.delete(uri, null, null) } catch (_: Exception) {}
            Bridge.h.post { if (!(ok && quiet.remove(id))) note(if (ok) "Sent $name to your Mac" else "$name didn't reach your Mac") }
        }
    }

    // Mac → phone

    fun receive(m: JSONObject) {
        val id = m.optString("id"); val name = m.optString("name", "From Mac").replace('/', '_')
        val isClip = m.optString("tag") == "clip"
        thread {
            val s = connect(m, id, m.optLong("size", -1))
            if (s == null) { Bridge.h.post { Bridge.send(Bridge.msg("net_fail").put("id", id)) }; return@thread }
            val ctx = Bridge.app
            val resolver = ctx.contentResolver
            var target: Uri? = null
            var err: String? = null
            try {
                DirectLink.busy(true)
                val sealer = Sealer(Base64.decode(m.optString("key"), Base64.DEFAULT))
                s.out.apply { write("GET $id\n".toByteArray()); flush() }
                val input = DataInputStream(s.inp.buffered(CHUNK + 64))
                var clipFile: java.io.File? = null
                if (isClip) {
                    // A picture for the clipboard: kept in the app's own cache, offered to whoever pastes it.
                    val dir = java.io.File(ctx.cacheDir, "clip").apply { deleteRecursively(); mkdirs() }
                    clipFile = java.io.File(dir, name.ifEmpty { "Clipboard.png" })
                    target = androidx.core.content.FileProvider.getUriForFile(ctx, "dev.gooblink.files", clipFile)
                } else {
                    val values = ContentValues().apply {
                        put(MediaStore.Downloads.DISPLAY_NAME, name)
                        put(MediaStore.Downloads.IS_PENDING, 1)
                    }
                    target = resolver.insert(MediaStore.Downloads.EXTERNAL_CONTENT_URI, values) ?: throw IllegalStateException("no place in Downloads")
                }
                var ended = false
                val progress = if (isClip) null else Progress("Receiving $name from your Mac", m.optLong("size", -1))
                var got = 0L
                try { (clipFile?.outputStream() ?: resolver.openOutputStream(target)!!).use { out ->
                    while (true) {
                        val len = input.readInt()
                        if (len < 16 || len > CHUNK + 64) throw IllegalStateException("bad piece")
                        val sealed = ByteArray(len); input.readFully(sealed)
                        val plain = sealer.open(sealed)
                        if (plain.isEmpty()) { ended = true; break }
                        out.write(plain)
                        got += plain.size
                        progress?.at(got)
                    }
                } } finally { progress?.end() }
                if (!ended) throw IllegalStateException("cut short")
                if (!isClip) resolver.update(target, ContentValues().apply { put(MediaStore.Downloads.IS_PENDING, 0) }, null, null)
            } catch (e: Exception) {
                err = e.message ?: e.javaClass.simpleName
                if (!isClip) target?.let { try { resolver.delete(it, null, null) } catch (_: Exception) {} }
                target = null
            } finally {
                s.close()
                DirectLink.busy(false)
            }
            val saved = target
            Bridge.h.post {
                Bridge.send(Bridge.msg("file_done").put("id", id).put("ok", saved != null).put("err", err.orEmpty()))
                if (isClip) { if (saved != null) Bridge.clipImageFromMac(saved) }
                else if (saved != null) note("$name from ${Bridge.ui.macName.ifEmpty { "your Mac" }} is in Downloads", saved, resolver.getType(saved))
                else note("$name didn't arrive from your Mac")
            }
        }
    }
}

/**
 * A Wi-Fi network of this phone's own for the Mac to join when the two share none. Starting one is closed to
 * ordinary apps; with root it is one shell command (`cmd wifi start-softap`), and that network carries no internet,
 * so nothing goes over mobile data. It is stopped again as soon as it has been idle for a while, whatever the Mac does.
 */
object DirectLink {
    private var on = false
    private var users = 0
    private val idle = Runnable { stop() }

    fun su(cmd: String): Pair<Int, String> = try {
        val p = ProcessBuilder("su", "-c", cmd).redirectErrorStream(true).start()
        val out = p.inputStream.bufferedReader().readText()
        if (p.waitFor(15, TimeUnit.SECONDS)) p.exitValue() to out else { p.destroy(); -2 to "timed out" }
    } catch (e: Exception) { -1 to (e.message ?: "no su") }

    /** Whether this app may run commands as root (it is on the root manager's list). */
    fun hasRoot(): Boolean = su("id -u").let { it.first == 0 && it.second.trim() == "0" }

    fun busy(yes: Boolean) = Bridge.h.post {
        users += if (yes) 1 else -1
        if (on) { Bridge.h.removeCallbacks(idle); if (users <= 0) Bridge.h.postDelayed(idle, 60_000) }
    }

    /** The link in use is the phone's ordinary hotspot, switched through Settings. */
    private var viaSettings = false

    private fun hotspot(on: Boolean, then: (Boolean, String) -> Unit) {
        val w = ClipWatcher.instance
        if (w == null) { then(false, ""); return }
        Bridge.h.post { w.setHotspot(on, then) }
    }

    private var ssidUp = ""

    /** adb was opened on the network for the Mac's sake and is to be closed again. */
    private var adbOpened = false

    /**
     * This phone's addresses and the port adb can be reached on. Wireless debugging has one only while the phone is
     * on a Wi-Fi network (Android switches it off otherwise, as on cellular). With `open`, asked for once the two
     * share the phone's own network, adb is opened on port 5555 instead; a computer still has to be one this phone
     * has authorised before, and the port is closed again when the network comes down.
     */
    fun adbInfo(open: Boolean) {
        thread {
            var port = su("getprop service.adb.tls.port").second.trim().toIntOrNull() ?: 0
            if (port <= 0 && open) {
                val r = su("setprop service.adb.tcp.port 5555 && stop adbd && start adbd")
                Log.d("GoobLink", "adb opened on the network: ${r.first}")
                if (r.first == 0) { port = 5555; adbOpened = true; Thread.sleep(1500) }
            }
            val ips = org.json.JSONArray()
            try {
                for (nif in java.net.NetworkInterface.getNetworkInterfaces()) {
                    if (!nif.isUp || nif.isLoopback) continue
                    for (a in nif.inetAddresses) if (a is java.net.Inet4Address) ips.put(a.hostAddress)
                }
            } catch (_: Exception) {}
            Bridge.h.post { Bridge.send(Bridge.msg("adb_info").put("port", port).put("ips", ips)) }
        }
    }

    private fun closeAdb() {
        if (!adbOpened) return
        adbOpened = false
        thread { val r = su("setprop service.adb.tcp.port -1 && stop adbd && start adbd"); Log.d("GoobLink", "adb closed on the network: ${r.first}") }
    }

    fun command(m: JSONObject) {
        // Asked again for the network that is already up (the Mac does this while it mirrors the screen):
        // nothing to start, only more time before it is taken down for being idle.
        if (m.optBoolean("on") && on && !viaSettings && m.optString("ssid") == ssidUp && ssidUp.isNotEmpty()) {
            Bridge.h.removeCallbacks(idle); Bridge.h.postDelayed(idle, if (m.optBoolean("hold")) 180_000 else 90_000)
            Bridge.send(Bridge.msg("softap_state").put("on", true).put("err", ""))
            return
        }
        if (!m.optBoolean("on")) {
            closeAdb()
            if (viaSettings) { viaSettings = false; on = false; Bridge.h.removeCallbacks(idle); hotspot(false) { _, _ -> } } else thread { stop() }
            return
        }
        val wantSettings = m.optString("mode") == "settings"
        val answerSettings: (Boolean, String) -> Unit = { ok, name ->
            Bridge.h.post {
                viaSettings = ok; on = ok
                Bridge.h.removeCallbacks(idle)
                if (ok) Bridge.h.postDelayed(idle, 240_000)          // joining by hand takes longer
                Bridge.send(Bridge.msg("softap_state").put("on", ok).put("real", true).put("ssid", name)
                    .put("err", if (ok) "" else "the phone's hotspot couldn't be switched on (it needs the clipboard accessibility service, and the phone unlocked)"))
            }
        }
        if (wantSettings) { hotspot(true, answerSettings); return }
        val ssid = m.optString("ssid").filter { it.isLetterOrDigit() || it == '-' }
        val pass = m.optString("pass").filter { it.isLetterOrDigit() }
        if (ssid.isEmpty() || pass.length < 8) return
        thread {
            // 5 GHz when the phone can (several times the room of 2.4 GHz, which matters for the screen in a window);
            // 2.4 GHz otherwise.
            var (code, out) = su("cmd wifi start-softap $ssid wpa2 $pass -b 5")
            if (code != 0 || !out.contains("enabled successfully")) { su("cmd wifi stop-softap"); val r = su("cmd wifi start-softap $ssid wpa2 $pass -b 2"); code = r.first; out = r.second }
            val ok = code == 0 && !out.contains("fail", ignoreCase = true) && !out.contains("error", ignoreCase = true)
            // No root here: the ordinary hotspot, switched through Settings, does the same job where it can.
            if (!ok && ClipWatcher.instance != null) { hotspot(true, answerSettings); return@thread }
            Bridge.h.post {
                on = ok
                ssidUp = if (ok) ssid else ""
                Bridge.h.removeCallbacks(idle)
                if (ok) Bridge.h.postDelayed(idle, if (m.optBoolean("hold")) 180_000 else 90_000)
                val why = when {
                    ok -> ""
                    code == -1 || out.contains("denied", ignoreCase = true) || out.contains("not found") ->
                        "the phone isn't rooted, or GoobLink isn't allowed root (allow it in the phone's root manager)"
                    else -> "the phone couldn't start its own network"
                }
                Log.d("GoobLink", "direct link: start -> $code")
                Bridge.send(Bridge.msg("softap_state").put("on", ok).put("err", why))
            }
        }
    }

    private fun stop() {
        closeAdb()
        if (!on) return
        on = false
        if (viaSettings) { viaSettings = false; hotspot(false) { _, _ -> }; return }
        thread { val r = su("cmd wifi stop-softap"); Log.d("GoobLink", "direct link: stop -> ${r.first}") }
    }
}

/**
 * Things an app on the Mac asks this phone to do through GoobLink: place a call, take a photo.
 * Both open a screen, which Android lets a background app do only in a few cases; having the clipboard
 * accessibility service on is one. Otherwise (or as well, for the photo) a notification asks to be tapped.
 */
object Asks {
    private fun start(i: Intent): Boolean = try {
        i.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        (ClipWatcher.instance ?: Bridge.app).startActivity(i); true
    } catch (e: Exception) { Log.w("GoobLink", "start: $e"); false }

    private fun askByNotification(id: Int, title: String, text: String, i: Intent) {
        val ctx = Bridge.app
        BridgeService.channels(ctx)
        val n = Notification.Builder(ctx, Links.CHANNEL).setSmallIcon(R.drawable.ic_bridge)
            .setContentTitle(title).setContentText(text).setAutoCancel(true)
            .setContentIntent(PendingIntent.getActivity(ctx, id, i.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK), PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT))
            .build()
        try { ctx.getSystemService(NotificationManager::class.java).notify(id, n) } catch (_: SecurityException) {}
    }

    /** Calls the number straight away when this app may place calls; otherwise opens the dialler with it filled in. */
    fun dial(number: String) {
        // Digits and a leading + only. * and # would make service codes (call forwarding and such), which no
        // request from another device gets to enter.
        val clean = (if (number.trim().startsWith("+")) "+" else "") + number.filter { it.isDigit() }
        if (clean.length < 3) return
        val uri = Uri.fromParts("tel", clean, null)
        val may = Bridge.app.checkSelfPermission(android.Manifest.permission.CALL_PHONE) == android.content.pm.PackageManager.PERMISSION_GRANTED
        val i = Intent(if (may) Intent.ACTION_CALL else Intent.ACTION_DIAL, uri)
        if (ClipWatcher.instance == null || !start(i)) askByNotification(301, "Call $clean", "Your Mac asked for this call. Tap to ${if (may) "place it" else "open the dialler"}.", Intent(i))
    }

    const val PHOTO_NOTE = 302

    fun photo(id: String) {
        val i = Intent(Bridge.app, PhotoActivity::class.java).putExtra("id", id)
        askByNotification(PHOTO_NOTE, "Your Mac wants a photo", "Tap to open the camera.", Intent(i))
        if (ClipWatcher.instance != null) start(i)
    }
}

/** Opens the camera for one picture and sends it to the Mac that asked. */
class PhotoActivity : Activity() {
    private var target: Uri? = null
    private var id = ""

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        id = intent?.getStringExtra("id").orEmpty()
        try { getSystemService(NotificationManager::class.java).cancel(Asks.PHOTO_NOTE) } catch (_: Exception) {}
        if (savedInstanceState != null) { target = savedInstanceState.getParcelable("target", Uri::class.java); return }
        if (id.isEmpty()) { finish(); return }
        val values = ContentValues().apply {
            put(MediaStore.Images.Media.DISPLAY_NAME, "Photo for Mac ${System.currentTimeMillis()}.jpg")
            put(MediaStore.Images.Media.MIME_TYPE, "image/jpeg")
            put(MediaStore.Images.Media.RELATIVE_PATH, "Pictures/GoobLink")
        }
        target = contentResolver.insert(MediaStore.Images.Media.EXTERNAL_CONTENT_URI, values)
        val capture = Intent(MediaStore.ACTION_IMAGE_CAPTURE).putExtra(MediaStore.EXTRA_OUTPUT, target)
            .addFlags(Intent.FLAG_GRANT_WRITE_URI_PERMISSION or Intent.FLAG_GRANT_READ_URI_PERMISSION)
        try { startActivityForResult(capture, 1) } catch (e: Exception) { fail("The phone has no camera app to take it with") }
    }

    override fun onSaveInstanceState(outState: Bundle) { super.onSaveInstanceState(outState); outState.putParcelable("target", target) }

    private fun fail(why: String) {
        target?.let { try { contentResolver.delete(it, null, null) } catch (_: Exception) {} }
        Bridge.send(Bridge.msg("photo_fail").put("id", id).put("why", why))
        finish()
    }

    @Deprecated("Deprecated in Java")
    override fun onActivityResult(requestCode: Int, resultCode: Int, data: Intent?) {
        super.onActivityResult(requestCode, resultCode, data)
        val t = target
        if (resultCode != RESULT_OK || t == null) { fail("No photo was taken"); return }
        if (!Bridge.ui.ready) { Toast.makeText(this, "Your Mac isn't connected; the photo is in Pictures/GoobLink", Toast.LENGTH_LONG).show(); finish(); return }
        Transfers.offer(t, "image/jpeg", tag = id)
        Toast.makeText(this, "Sending to Mac", Toast.LENGTH_SHORT).show()
        finish()
    }
}

/**
 * A Bluetooth data channel (L2CAP) on the link to the Mac that is already there. Far quicker than the messages'
 * path, and it needs no network at all: this is how a small file crosses when Wi-Fi offers no way. The phone
 * listens; told the channel's number, the Mac opens it. What travels is sealed like any file, so the channel
 * itself asks for no pairing of its own.
 */
object BtChannel {
    private var server: android.bluetooth.BluetoothServerSocket? = null
    private val arrivals = java.util.concurrent.LinkedBlockingQueue<android.bluetooth.BluetoothSocket>()
    private val turn = Any()
    /** A file is on its way over a channel right now. */
    @Volatile var busy = false

    @android.annotation.SuppressLint("MissingPermission")
    private fun psm(): Int {
        server?.let { return it.psm }
        return try {
            val adapter = Bridge.app.getSystemService(android.bluetooth.BluetoothManager::class.java)?.adapter ?: return 0
            val s = adapter.listenUsingInsecureL2capChannel()
            server = s
            thread(name = "gooblink-l2cap") {
                try { while (true) arrivals.put(s.accept()) } catch (e: Exception) { Log.d("GoobLink", "data channel closed: $e") }
                try { s.close() } catch (_: Exception) {}
                if (server === s) server = null          // Bluetooth went off: listen anew next time
            }
            s.psm
        } catch (e: Exception) { Log.w("GoobLink", "data channel: $e"); 0 }
    }

    /** Asks the Mac to open a channel for this file and waits for it; one file at a time. */
    fun await(id: String): android.bluetooth.BluetoothSocket? = synchronized(turn) {
        val n = psm()
        if (n <= 0) return null
        while (true) { val stale = arrivals.poll() ?: break; try { stale.close() } catch (_: Exception) {} }
        Bridge.h.post { Bridge.send(Bridge.msg("l2cap").put("id", id).put("psm", n)) }
        arrivals.poll(9, TimeUnit.SECONDS)
    }
}

/**
 * What the Mac last said it was playing, for carrying on here while it sleeps (asleep it answers nothing). Held in
 * memory only: it is gone when the app is stopped, and nothing of it is written to storage.
 */
object MacSnap {
    private var snap: JSONObject? = null
    private var at = 0L

    fun got(m: JSONObject) {
        val title = m.optString("title")
        // Nothing loaded on the Mac any more: the song it had stays on offer.
        if (title.isNotEmpty()) { snap = m; at = android.os.SystemClock.elapsedRealtime() }
        val s = snap
        Bridge.setUi { it.copy(macSnap = s?.optString("title").orEmpty()) }
    }

    /**
     * Plays it in the phone's player. A Mac that was asleep stopped where it said; one left behind playing went
     * on, so the song starts where it would be by now, or, past its end, with the next one. False when there is
     * nothing (recent) to play.
     */
    fun carryOn(): Boolean {
        val s = snap ?: return false
        val since = android.os.SystemClock.elapsedRealtime() - at
        if (s.optString("title").isEmpty() || since > 24 * 3600_000L) return false
        var title = s.optString("title"); var artist = s.optString("artist"); var album = s.optString("album")
        var pos = s.optLong("pos")
        var queue = s.optJSONArray("queue") ?: org.json.JSONArray()
        val dur = s.optLong("dur")
        if (s.optBoolean("playing") && !s.optBoolean("sleeping")) {
            pos += since
            val next = queue.optJSONObject(0)
            if (dur > 0 && pos > dur - 2000 && next != null) {
                title = next.optString("t"); artist = next.optString("a"); album = next.optString("al"); pos = 0
                queue = org.json.JSONArray().also { rest -> for (i in 1 until queue.length()) rest.put(queue.get(i)) }
            } else if (dur > 0) pos = pos.coerceAtMost((dur - 5000).coerceAtLeast(0))
        }
        PhoneMedia.command(JSONObject().put("cmd", "playsearch").put("title", title).put("artist", artist)
            .put("album", album).put("pos", pos).put("playing", true).put("pkg", "").put("queue", queue))
        return true
    }
}

/**
 * The phone's screen as it is now, sent to the Mac's clipboard like a copied picture. Taken with root
 * (`screencap`), since no ordinary app may capture the screen without asking each time.
 */
object Screenshot {
    fun take() {
        thread {
            val fail = { why: String -> Bridge.h.post { Bridge.send(Bridge.msg("shot_fail").put("why", why)) }; Unit }
            try {
                val p = ProcessBuilder("su", "-c", "screencap -p").start()
                val png = p.inputStream.readBytes()
                if (!p.waitFor(15, TimeUnit.SECONDS) || p.exitValue() != 0 || png.size < 100) {
                    fail("A screenshot of the phone needs root (allow GoobLink in the phone's root manager)"); return@thread
                }
                // A JPEG is a tenth of the size, which is what lets it cross over Bluetooth.
                val bmp = android.graphics.BitmapFactory.decodeByteArray(png, 0, png.size) ?: run { fail("The phone's screenshot couldn't be read"); return@thread }
                val dir = java.io.File(Bridge.app.cacheDir, "clip").apply { mkdirs() }
                val file = java.io.File(dir, "Phone screenshot.jpg")
                file.outputStream().use { bmp.compress(android.graphics.Bitmap.CompressFormat.JPEG, 90, it) }
                val uri = androidx.core.content.FileProvider.getUriForFile(Bridge.app, "dev.gooblink.files", file)
                Bridge.h.post { Transfers.offer(uri, "image/jpeg", "clip") }
            } catch (e: Exception) { fail("A screenshot of the phone needs root (allow GoobLink in the phone's root manager)") }
        }
    }
}
