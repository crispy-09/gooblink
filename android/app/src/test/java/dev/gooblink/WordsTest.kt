package dev.gooblink

import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

/** The same cases as the computer's internal/files/words_test.go and frontend/src/lib/transfer.test.js. */
class WordsTest {
    @Test fun timeLeft() {
        val cases = listOf(
            -1 to "", 0 to "a few seconds left", 9 to "a few seconds left", 10 to "about 10 s left", 12 to "about 10 s left",
            13 to "about 15 s left", 47 to "about 45 s left", 57 to "about 55 s left", 58 to "about 1 min left",
            89 to "about 1 min left", 90 to "about 2 min left", 200 to "about 3 min left", 3569 to "about 59 min left",
            3570 to "about 1 h left", 4800 to "about 1 h 20 min left", 7200 to "about 2 h left", 36000 to "about 10 h left",
        )
        for ((s, want) in cases) assertEquals("timeLeft($s)", want, TransferWords.timeLeft(s))
    }

    @Test fun bytes() {
        assertEquals("0 bytes", TransferWords.bytes(0))
        assertEquals("512 KB", TransferWords.bytes(512L * 1024))
        assertEquals("3 MB", TransferWords.bytes(3L shl 20))
        assertEquals("120 MB", TransferWords.bytes(120L shl 20))
        assertEquals("1.4 GB", TransferWords.bytes(1434L shl 20))
    }

    @Test fun labelAndDetail() {
        val mb = 1L shl 20
        assertEquals("Sending photo.jpg", TransferWords.label("photo.jpg", true, 1, 1))
        assertEquals("0 bytes of 3 MB", TransferWords.detail(0, 3 * mb, -1))
        assertEquals("", TransferWords.detail(0, 3 * mb, -1, short = true))
        assertEquals("Receiving film.mov", TransferWords.label("film.mov", false, 1, 1))
        assertEquals("120 MB of 1.4 GB · about 3 min left", TransferWords.detail(120 * mb, 1434 * mb, 200))
        assertEquals("about 3 min left", TransferWords.detail(120 * mb, 1434 * mb, 200, short = true))
        assertEquals("Sending b.png (2 of 5)", TransferWords.label("b.png", true, 2, 5))
        assertEquals("512 KB of 2 MB · about 25 s left", TransferWords.detail(512L * 1024, 2 * mb, 25))
        assertEquals("a few seconds left", TransferWords.detail(0, 0, 4))
    }

    /** Uneven pieces at a steady speed: the time left never goes up from one look to the next; a real slowdown raises it. */
    @Test fun smoothed() {
        val b = Batch("b", true, 1, 0)
        b.files["f"] = Batch.File("f", 1, 100L shl 20)
        val f = b.files["f"]!!
        assertEquals(-1, b.now(500).secondsLeft)
        var prev = -1
        for (i in 2..40) {
            if (i % 2 == 0) f.moved += 1L shl 20
            val left = b.now(i * 500L).secondsLeft
            assertTrue("estimate at ${i / 2.0} s", left >= 0)
            if (prev >= 0) assertTrue("went up from $prev to $left", left <= prev)
            prev = left
        }
        assertTrue("about 80 s, got $prev", prev in 60..110)
        for (i in 41..60) { f.moved += 100L shl 10; b.now(i * 500L) }
        assertTrue("after a slowdown ${b.left}", b.left >= 3 * prev)
    }

    @Test fun batchWhichFile() {
        val b = Batch("b", false, 3, 0)
        b.files["1"] = Batch.File("a.jpg", 1, 100); b.files["2"] = Batch.File("b.jpg", 2, 100)
        b.files["3"] = Batch.File("c.jpg", 3, 100)
        var now = b.now(0)
        assertEquals("a.jpg", now.name); assertEquals(1, now.index); assertEquals(3, now.count); assertEquals(300L, now.total)
        b.files["1"]!!.apply { over = true; moved = 100 }; b.ended = 1
        now = b.now(0)
        assertEquals("b.jpg", now.name); assertEquals(2, now.index); assertEquals(100L, now.bytes)
    }
}
