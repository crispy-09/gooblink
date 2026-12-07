package dev.gooblink

import android.app.NotificationManager
import android.net.Uri
import android.os.ParcelFileDescriptor
import android.util.Base64
import org.json.JSONArray
import org.json.JSONObject
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config
import org.robolectric.shadows.ShadowLooper
import java.io.DataInputStream
import java.io.File
import java.net.ServerSocket
import java.util.UUID
import java.util.concurrent.CopyOnWriteArrayList

/**
 * Cancelling a transfer on the phone's side (Transfers in Continuity.kt, PROTOCOL.md "Cancelling a transfer"): the
 * notification's Cancel, the computer's file_cancel, a batch as a whole, a file of a cancelled batch offered late,
 * and a file cut off midway over a real (loopback) connection standing in for the computer.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class TransferCancelTest {
    private val app get() = RuntimeEnvironment.getApplication()
    private val sent = CopyOnWriteArrayList<JSONObject>()

    @Before fun capture() { Transfers.sender = { sent += it }; Transfers.cancelGrace = 300 }
    @After fun restore() { Transfers.sender = { Bridge.send(it) }; Transfers.cancelGrace = 3000 }

    private fun sent(t: String) = sent.filter { it.optString("t") == t }
    private fun idle() = ShadowLooper.idleMainLooper()
    private fun until(what: String, ok: () -> Boolean) {
        val deadline = System.currentTimeMillis() + 10_000
        while (!ok()) {
            ShadowLooper.idleMainLooper(600, java.util.concurrent.TimeUnit.MILLISECONDS) // the clock moves on too
            if (System.currentTimeMillis() > deadline) throw AssertionError("waited in vain for $what")
            Thread.sleep(20)
        }
    }
    private fun file(bytes: Int): Pair<Uri, ParcelFileDescriptor> {
        val f = File(app.cacheDir, "t-${UUID.randomUUID()}.bin").apply { writeBytes(ByteArray(bytes) { it.toByte() }) }
        return Uri.fromFile(f) to ParcelFileDescriptor.open(f, ParcelFileDescriptor.MODE_READ_ONLY)
    }
    private val notes get() = shadowOf(app.getSystemService(NotificationManager::class.java)).allNotifications
    private fun progressNotes() = notes.filter { it.channelId == Transfers.PROGRESS_CHANNEL }
    private fun uuid() = UUID.randomUUID().toString().uppercase()

    @Test fun cancelFromTheNotificationBeforeTheComputerFetches() {
        val batch = uuid()
        repeat(2) { val (u, fd) = file(1000); Transfers.offer(u, "application/octet-stream", held = fd, batch = batch, n = it + 1, of = 2) }
        val reqs = sent("file_req")
        assertEquals(2, reqs.size)
        assertEquals(batch, reqs[0].getString("batch")); assertEquals(2, reqs[1].getInt("n")); assertEquals(2, reqs[1].getInt("of"))
        // One notification for both, with its Cancel, in the computer's words.
        val n = progressNotes().single()
        assertEquals("Sending ${reqs[0].getString("name")} (1 of 2)", n.extras.getString("android.title"))
        assertEquals("Cancel", n.actions.single().title)

        assertTrue(Transfers.cancel(batch))
        idle()
        val c = sent("file_cancel").single()
        assertEquals(batch, c.getString("batch"))
        assertTrue(progressNotes().isEmpty())
        assertFalse("cancelled twice", Transfers.cancel(batch))
        // The computer's file_go for one of them, late: nothing is sent.
        Transfers.go(JSONObject().put("t", "file_go").put("id", reqs[1].getString("id")).put("port", 1).put("ips", JSONArray()))
        idle()
        assertTrue(sent("net_fail").isEmpty())
    }

    @Test fun theComputerCancelsFilesNotFetchedYet() {
        val batch = uuid()
        repeat(2) { val (u, fd) = file(1000); Transfers.offer(u, null, held = fd, batch = batch, n = it + 1, of = 2) }
        Transfers.cancelled(JSONObject().put("t", "file_cancel").put("id", sent("file_req")[0].getString("id")).put("batch", batch))
        idle()
        assertTrue(progressNotes().isEmpty())
        assertTrue("nothing goes back", sent("file_cancel").isEmpty())
        assertTrue(notes.any { it.extras.getString("android.title") == "Sending 2 files cancelled on the computer" })
        // More of that batch offered by the computer after its cancel are turned down (the phone's own cancel, too).
        Transfers.cancel(batch)
        val late = uuid()
        Transfers.receive(JSONObject().put("t", "file_offer").put("id", late).put("name", "x").put("batch", batch).put("n", 3).put("of", 3))
        idle()
        assertTrue(sent("file_cancel").any { it.getString("id") == late })
    }

    /** The phone sends a big file to a "computer" that stops reading; Cancel cuts it off and tells the computer. */
    @Test fun cancelWhileSending() {
        val server = ServerSocket(0)
        val key = ByteArray(32) { 7 }
        val (u, fd) = file(48 shl 20)
        Transfers.offer(u, null, held = fd)
        val id = sent("file_req").single().getString("id")
        val closed = java.util.concurrent.atomic.AtomicBoolean(false)
        val computer = Thread {
            server.accept().use { s ->
                val inp = DataInputStream(s.getInputStream())
                val head = ByteArray(41); inp.readFully(head)
                assertEquals("PUT $id\n", String(head))
                val len = inp.readInt(); inp.readFully(ByteArray(len)) // one piece, then it reads no more…
                Thread.sleep(1500)
                try { while (inp.read(ByteArray(65536)) >= 0) {} } catch (_: Exception) {}
                closed.set(true) // …until the phone hangs up
            }
        }.apply { start() }
        Transfers.go(JSONObject().put("t", "file_go").put("id", id).put("port", server.localPort)
            .put("ips", JSONArray().put("127.0.0.1")).put("key", Base64.encodeToString(key, Base64.NO_WRAP)).put("via", "wifi"))
        until("a piece crossing") { progressNotes().any { (it.extras.getCharSequence("android.text") ?: "").let { t -> t.contains(" of ") && !t.startsWith("0 bytes") } } }
        assertTrue(Transfers.cancel(id))
        computer.join(10_000); idle()
        assertTrue("the connection was closed", closed.get())
        val c = sent("file_cancel").single()
        assertEquals(id, c.getString("id"))
        until("the notification gone") { progressNotes().isEmpty() }
        assertFalse("no failure said", notes.any { (it.extras.getString("android.title") ?: "").contains("didn't reach") })
        server.close()
    }

    /** The computer sends a file and the phone's Cancel stops it: the computer is told, with file_done "cancelled". */
    @Test fun cancelWhileReceiving() {
        val server = ServerSocket(0)
        val key = ByteArray(32) { 9 }
        val id = uuid()
        val computer = Thread {
            try {
                server.accept().use { s ->
                    val out = java.io.DataOutputStream(s.getOutputStream())
                    val sealer = Sealer(key)
                    s.getInputStream().read(ByteArray(41))
                    repeat(4) { val p = sealer.seal(ByteArray(65536)); out.writeInt(p.size); out.write(p); out.flush() }
                    Thread.sleep(5000) // and then nothing: the phone gives up only by cancelling
                }
            } catch (_: Exception) {}
        }.apply { start() }
        Transfers.receive(JSONObject().put("t", "file_offer").put("id", id).put("name", "film.mov").put("size", 10L shl 20)
            .put("port", server.localPort).put("ips", JSONArray().put("127.0.0.1")).put("key", Base64.encodeToString(key, Base64.NO_WRAP)).put("via", "wifi"))
        until("the notification") { progressNotes().isNotEmpty() }
        assertEquals("Receiving film.mov", progressNotes().single().extras.getString("android.title"))
        assertTrue(Transfers.cancel(id))
        until("the computer told") { sent("file_done").isNotEmpty() }
        assertEquals(id, sent("file_cancel").single().getString("id"))
        val done = sent("file_done").single()
        assertFalse(done.getBoolean("ok")); assertEquals("cancelled", done.getString("err"))
        until("the notification gone") { progressNotes().isEmpty() }
        server.close()
    }
}
