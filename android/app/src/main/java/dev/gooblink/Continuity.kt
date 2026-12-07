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

/**
 * Files go over Wi-Fi: the Mac listens, this phone connects, and each file is encrypted with a key the Mac sent
 * over the Bluetooth link. A file is cut into pieces, each sealed and sent with its length; an empty piece ends it.
 *
 * Files sent together are one batch (`batch`, `n`, `of` on `file_req` and `file_offer`): one notification with one
 * Cancel. Cancelling (here, or `file_cancel` from the computer, `PROTOCOL.md`) stops what is crossing at once,
 * throws away a file arriving here, drops files not fetched yet, and tells the other side; a file already whole
 * here is kept, and a file whose last piece has gone is the computer's to decide (its answer on the connection).
 */
object Transfers {
    private const val CHUNK = 64 * 1024
    private val outgoing = HashMap<String, Pair<Uri, String>>()     // id → (file, name); also the lock for what follows
    private var noteId = 200

    /** Sends to the computer; tests put their own here. */
    @Volatile internal var sender: (JSONObject) -> Unit = { Bridge.send(it) }
    private fun say(m: JSONObject) = Bridge.h.post { sender(m) }

    /** How long a side whose connection broke waits for the other's `file_cancel` before calling it failed. */
    internal var cancelGrace = 3000L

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
    const val ACTION_CANCEL = "dev.gooblink.CANCEL_TRANSFER"

    /** One file crossing, as far as cancelling goes. */
    private class Xfer(val batch: String, val sending: Boolean) {
        @Volatile var conn: Conn? = null
        var cancelled = false
        var byComputer = false
        var committed = false   // receiving: whole and kept (past cancelling); sending: the last piece written
        var late = false        // sending: cancelled after the last piece went; the computer's answer decides
        val gone = java.util.concurrent.CountDownLatch(1)
    }
    private val xfers = HashMap<String, Xfer>()
    private val goneBatches = HashSet<String>()
    private val batchOf = HashMap<String, String>()     // file id → its batch
    private val batches = HashMap<String, Batch>()
    private val noteOf = HashMap<String, Int>()          // batch → its notification

    private fun clock() = android.os.SystemClock.elapsedRealtime()

    // ---- the notification: one per batch, a bar, the words, Cancel ----

    private fun join(id: String, batch: String, sending: Boolean, name: String, n: Int, of: Int, size: Long) {
        val (b, now) = synchronized(outgoing) {
            batchOf[id] = batch
            val b = batches.getOrPut(batch) { Batch(batch, sending, of, clock()).also { noteOf[batch] = noteId++ } }
            b.of = maxOf(b.of, of, b.files.size + 1)
            b.files[id] = Batch.File(name, n, size)
            b to b.now(clock())
        }
        show(b, now)   // at once, with its Cancel, before anything has moved
    }

    private val lastShown = HashMap<String, Long>()

    private fun moved(id: String, done: Long) {
        val (b, now) = synchronized(outgoing) {
            val b = batches[batchOf[id]] ?: return
            val f = b.files[id] ?: return
            f.moved = done
            val t = clock()
            if (t - (lastShown[b.id] ?: 0L) < 500) return
            lastShown[b.id] = t
            b to b.now(t)
        }
        show(b, now)
    }

    private fun show(b: Batch, now: Batch.Now) {
        val ctx = Bridge.app
        BridgeService.channels(ctx)
        val cancel = PendingIntent.getBroadcast(ctx, noteOf[b.id] ?: 0,
            Intent(ACTION_CANCEL).setPackage(ctx.packageName).setClass(ctx, CancelReceiver::class.java).putExtra("id", b.id),
            PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)
        val pct = (now.fraction * 100).toInt().coerceIn(0, 100)
        val n = Notification.Builder(ctx, PROGRESS_CHANNEL).setSmallIcon(R.drawable.ic_bridge)
            .setContentTitle(TransferWords.label(now.name, b.sending, now.index, now.count))
            .setContentText(TransferWords.detail(now.bytes, now.total, now.secondsLeft))
            .setProgress(100, pct, now.total <= 0 && now.bytes == 0L).setOngoing(true).setOnlyAlertOnce(true)
            .addAction(Notification.Action.Builder(android.graphics.drawable.Icon.createWithResource(ctx, R.drawable.ic_bridge), "Cancel", cancel).build())
            .build()
        try { ctx.getSystemService(NotificationManager::class.java).notify(noteOf[b.id] ?: return, n) } catch (_: SecurityException) {}
        GlyphProgress.show(now.fraction)
    }

    /** A file's end in its batch; the notification goes once every file of it has ended. */
    private fun over(id: String, ok: Boolean) {
        val ended = synchronized(outgoing) {
            val batch = batchOf.remove(id) ?: return
            val b = batches[batch] ?: return
            val f = b.files[id] ?: return
            if (f.over) return
            f.over = true; b.ended++
            if (ok && f.size > 0) f.moved = f.size
            if (!b.done) null else { batches.remove(batch); lastShown.remove(batch); noteOf.remove(batch) }
        } ?: return
        try { Bridge.app.getSystemService(NotificationManager::class.java).cancel(ended) } catch (_: Exception) {}
        GlyphProgress.end()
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
        val closed = java.util.concurrent.atomic.AtomicBoolean(false)
        return Conn(b.inputStream, b.outputStream, {
            if (closed.compareAndSet(false, true)) {
                Thread.sleep(300); b.close(); BtChannel.busy = false; Bridge.fastLink(false)
                Log.d("GoobLink", "data channel closed after ${android.os.SystemClock.elapsedRealtime() - began} ms")
            }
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

    // ---- cancelling ----

    /**
     * Cancels from this phone (the notification's Cancel): `id` is a batch's or a file's, and the whole batch goes.
     * Returns whether anything was cancelled.
     */
    fun cancel(id: String): Boolean {
        var first: String? = null
        val closing = ArrayList<Conn>()
        val dropped = ArrayList<String>()
        val batch = synchronized(outgoing) {
            val batch = batchOf[id] ?: id
            goneBatches.add(batch)
            batches[batch]?.cancelled = true
            for ((fid, x) in xfers) {
                if ((fid != id && x.batch != batch) || x.cancelled || x.late) continue
                if (!x.committed) { x.cancelled = true; x.gone.countDown(); x.conn?.let { closing += it }; first = fid }
                else if (x.sending) { x.late = true; first = fid }
            }
            for (fid in outgoing.keys.toList()) {
                if ((fid == id || batchOf[fid] == batch) && fid !in trying && fid !in xfers) {
                    drop(fid, null); dropped += fid; first = fid
                }
            }
            batch
        }
        val f = first ?: return false
        closing.forEach { c -> thread { c.close() } }
        dropped.forEach { over(it, false) }
        say(Bridge.msg("file_cancel").put("id", f).apply { if (batch != f) put("batch", batch) })
        return true
    }

    /** `file_cancel`: the computer cancelled a file, and with `batch` every file of that batch. Nothing goes back. */
    fun cancelled(m: JSONObject) {
        val id = m.optString("id"); val batch = m.optString("batch")
        val closing = ArrayList<Conn>()
        val dropped = ArrayList<String>()
        val names = synchronized(outgoing) {
            if (batch.isNotEmpty()) goneBatches.add(batch)
            batches[batch.ifEmpty { batchOf[id] ?: id }]?.let { it.cancelled = true; it.byComputer = true }
            for ((fid, x) in xfers) {
                if ((fid != id && (batch.isEmpty() || x.batch != batch)) || x.cancelled) continue
                if (x.committed && !x.sending) continue        // whole here: kept
                x.cancelled = true; x.byComputer = true; x.gone.countDown(); x.conn?.let { closing += it }
            }
            val names = ArrayList<String>()
            for (fid in outgoing.keys.toList()) {
                if ((fid == id || (batch.isNotEmpty() && batchOf[fid] == batch)) && fid !in trying && fid !in xfers) {
                    outgoing[fid]?.second?.let { names += it }
                    drop(fid, null); dropped += fid
                }
            }
            names
        }
        closing.forEach { c -> thread { c.close() } }
        dropped.forEach { over(it, false) }
        if (names.isNotEmpty()) note(if (names.size == 1) "Sending ${names[0]} cancelled on the computer" else "Sending ${names.size} files cancelled on the computer")
    }

    /** After a broken connection: waits a little for the other side's `file_cancel`; whether it was cancelled. */
    private fun settle(id: String, x: Xfer, broke: Boolean): Boolean {
        if (broke && !synchronized(outgoing) { x.cancelled || x.late }) x.gone.await(cancelGrace, java.util.concurrent.TimeUnit.MILLISECONDS)
        return synchronized(outgoing) { xfers.remove(id); x.cancelled || x.late }
    }

    /** Gives a file its connection, or closes it when the file was cancelled while it was being made. */
    private fun attach(x: Xfer, c: Conn): Boolean {
        val ok = synchronized(outgoing) { if (!x.cancelled) x.conn = c; !x.cancelled }
        if (!ok) c.close()
        return ok
    }

    /** The last piece: past cancelling from now on, unless it was cancelled first (false). */
    private fun commit(x: Xfer): Boolean = synchronized(outgoing) { if (!x.cancelled) x.committed = true; !x.cancelled }

    private class Cancelled : Exception("cancelled")

    // phone → Mac

    /**
     * `held`: the file already open (a share checked it), used as it is instead of opening the address again.
     * `batch`, `n`, `of`: one of several files shared together (one notification, cancelled as a whole).
     */
    fun offer(uri: Uri, type: String?, tag: String? = null, held: android.os.ParcelFileDescriptor? = null,
              batch: String? = null, n: Int = 1, of: Int = 1) {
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
        val held = held ?: try { ctx.contentResolver.openFileDescriptor(uri, "r") } catch (e: Exception) { null }
        if (held == null) { note("Couldn't read $name"); return }
        // Not every app that shares a file says how big it is; the open file does.
        if (size < 0) size = try { held.statSize } catch (e: Exception) { -1 }
        if (batch != null && synchronized(outgoing) { batch in goneBatches }) { try { held.close() } catch (_: Exception) {}; return }
        synchronized(outgoing) { outgoing[id] = uri to name; fds[id] = held }
        val req = Bridge.msg("file_req").put("id", id).put("name", name).put("size", size).put("mime", type ?: ctx.contentResolver.getType(uri).orEmpty())
        if (batch != null) req.put("batch", batch).put("n", n).put("of", of)
        if (tag != null) { req.put("tag", tag); quiet.add(id); if (tag != "clip") takenForMac.add(id) }
        else join(id, batch ?: id, true, name, n, of, size)
        sender(req)
        // The Mac answers at once when it is there to answer; a file it never asks for isn't held open for ever.
        Bridge.h.postDelayed({ if (synchronized(outgoing) { id in outgoing && id !in started }) { drop(id, "Your Mac didn't take $name"); over(id, false) } }, 60_000)
    }
    private val fds = HashMap<String, android.os.ParcelFileDescriptor>()
    /** Files that are part of something else (a photo the Mac asked for): no "sent" notification of their own. */
    private val quiet: MutableSet<String> = java.util.concurrent.ConcurrentHashMap.newKeySet()

    private val started = HashSet<String>()
    private val trying = HashSet<String>()
    /** Photos taken only because the Mac asked: not kept on the phone once they have arrived there. */
    private val takenForMac: MutableSet<String> = java.util.concurrent.ConcurrentHashMap.newKeySet()

    private fun drop(id: String, why: String?) {
        synchronized(outgoing) { outgoing.remove(id); started.remove(id); fds.remove(id)?.let { try { it.close() } catch (_: Exception) {} } }
        quiet.remove(id)
        if (why != null) note(why)
    }

    /** The Mac won't take a file this phone offered (receiving is switched off there). */
    fun refused(m: JSONObject) {
        val id = m.optString("id")
        val name = synchronized(outgoing) { outgoing[id]?.second } ?: return
        if (m.optBoolean("quiet")) { quiet.add(id); synchronized(outgoing) { outgoing.remove(id); fds.remove(id)?.let { try { it.close() } catch (_: Exception) {} } }; return }
        drop(id, "$name wasn't sent: ${m.optString("why", "your Mac refused it")}")
        over(id, false)
    }

    /** The Mac is ready for a file this phone offered. */
    fun go(m: JSONObject) {
        val id = m.optString("id")
        // One attempt at a time for a file: a second "go" while the first is still trying would only race it.
        val (x, name, fd) = synchronized(outgoing) {
            val name = outgoing[id]?.second ?: return
            val fd = fds[id] ?: return
            if (id in trying) return
            trying.add(id); started.add(id)
            Triple(Xfer(batchOf[id] ?: id, true).also { xfers[id] = it }, name, fd)
        }
        thread {
            val s = connect(m, id, try { fd.statSize } catch (e: Exception) { -1 })
            if (s == null) {
                val gone = settle(id, x, false)
                synchronized(outgoing) { trying.remove(id) }
                if (gone) finishSending(id, name, ok = false, cancelled = true, x = x)
                else say(Bridge.msg("net_fail").put("id", id))
                return@thread
            }
            if (!attach(x, s)) { settle(id, x, false); finishSending(id, name, ok = false, cancelled = true, x = x); return@thread }
            var ok = false
            try {
                DirectLink.busy(true)
                val sealer = Sealer(Base64.decode(m.optString("key"), Base64.DEFAULT))
                val out = DataOutputStream(s.out.buffered(CHUNK + 64))
                out.write("PUT $id\n".toByteArray())
                android.os.ParcelFileDescriptor.AutoCloseInputStream(android.os.ParcelFileDescriptor.dup(fd.fileDescriptor)).use { input ->
                    // Smaller pieces over Bluetooth, so the bar moves more than once a second.
                    val buf = ByteArray(if (s.overBluetooth) 16 * 1024 else CHUNK)
                    var sent = 0L
                    while (true) {
                        val n = input.read(buf)
                        if (n <= 0 && !commit(x)) throw Cancelled()
                        val sealed = sealer.seal(if (n <= 0) ByteArray(0) else buf.copyOf(n))
                        out.writeInt(sealed.size); out.write(sealed)
                        if (n <= 0) break
                        out.flush()
                        sent += n
                        moved(id, sent)
                    }
                }
                out.flush()
                ok = s.inp.read() == 1          // the Mac has it all
            } catch (e: Exception) { if (e !is Cancelled) Log.w("GoobLink", "send file: $e") } finally {
                s.close()
                DirectLink.busy(false)
            }
            val gone = settle(id, x, !ok)
            synchronized(outgoing) { trying.remove(id) }
            finishSending(id, name, ok, gone && !ok, x)
        }
    }

    private fun finishSending(id: String, name: String, ok: Boolean, cancelled: Boolean, x: Xfer) {
        val uri = synchronized(outgoing) { outgoing[id]?.first }
        synchronized(outgoing) { outgoing.remove(id); started.remove(id); fds.remove(id)?.let { try { it.close() } catch (_: Exception) {} } }
        if (takenForMac.remove(id) && ok && uri != null) try { Bridge.app.contentResolver.delete(uri, null, null) } catch (_: Exception) {}
        over(id, ok)
        Bridge.h.post {
            when {
                ok -> if (!quiet.remove(id)) note("Sent $name to your Mac")
                cancelled -> { quiet.remove(id); if (x.byComputer) note("Sending $name cancelled on the computer") }
                else -> { quiet.remove(id); note("$name didn't reach your Mac") }
            }
        }
    }

    // Mac → phone

    fun receive(m: JSONObject) {
        val id = m.optString("id"); val name = m.optString("name", "From Mac").replace('/', '_')
        val isClip = m.optString("tag") == "clip"
        val batch = m.optString("batch").ifEmpty { id }
        if (synchronized(outgoing) { batch != id && batch in goneBatches }) {
            // One more file of a batch cancelled here: the computer is told again, nothing is fetched.
            say(Bridge.msg("file_cancel").put("id", id).put("batch", batch)); return
        }
        val x = Xfer(batch, false)
        synchronized(outgoing) { xfers[id] = x }
        if (!isClip) join(id, batch, false, name, m.optInt("n", 1), m.optInt("of", 1), m.optLong("size", -1))
        thread {
            val s = connect(m, id, m.optLong("size", -1))
            if (s == null) {
                val gone = settle(id, x, false)
                over(id, false)
                if (!gone) say(Bridge.msg("net_fail").put("id", id))
                return@thread
            }
            if (!attach(x, s)) { settle(id, x, false); over(id, false); say(Bridge.msg("file_done").put("id", id).put("ok", false).put("err", "cancelled")); return@thread }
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
                var got = 0L
                (clipFile?.outputStream() ?: resolver.openOutputStream(target)!!).use { out ->
                    while (true) {
                        val len = input.readInt()
                        if (len < 16 || len > CHUNK + 64) throw IllegalStateException("bad piece")
                        val sealed = ByteArray(len); input.readFully(sealed)
                        val plain = sealer.open(sealed)
                        if (plain.isEmpty()) { if (!commit(x)) throw Cancelled(); ended = true; break }
                        out.write(plain)
                        got += plain.size
                        if (!isClip) moved(id, got)
                    }
                }
                if (!ended) throw IllegalStateException("cut short")
                if (!isClip) resolver.update(target, ContentValues().apply { put(MediaStore.Downloads.IS_PENDING, 0) }, null, null)
            } catch (e: Exception) {
                err = e.message ?: e.javaClass.simpleName
                // Nothing half-written stays in Downloads (a cancel, a cut, a bad piece alike).
                if (!isClip) target?.let { try { resolver.delete(it, null, null) } catch (_: Exception) {} }
                target = null
            } finally {
                s.close()
                DirectLink.busy(false)
            }
            val saved = target
            val gone = settle(id, x, saved == null) && saved == null
            over(id, saved != null)
            Bridge.h.post {
                sender(Bridge.msg("file_done").put("id", id).put("ok", saved != null).put("err", if (gone) "cancelled" else err.orEmpty()))
                if (isClip) { if (saved != null) Bridge.clipImageFromMac(saved) }
                else if (saved != null) note("$name from ${Bridge.ui.macName.ifEmpty { "your Mac" }} is in Downloads", saved, resolver.getType(saved))
                else if (gone) { if (x.byComputer) note("Receiving $name cancelled on the computer") }
                else note("$name didn't arrive from your Mac")
            }
        }
    }
}

/** The transfer notification's Cancel. Not exported: only this app's own notification reaches it. */
class CancelReceiver : android.content.BroadcastReceiver() {
    override fun onReceive(context: android.content.Context, intent: Intent) {
        val id = intent.getStringExtra("id") ?: return
        Transfers.cancel(id)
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
