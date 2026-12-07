package dev.gooblink

import org.junit.Assert.assertEquals
import org.junit.Test

/** Which queue goes to the computer: what the player shows, or what this app gave it (PhoneMedia.pickQueue). */
class QueuePickTest {
    private val eq = { a: String, b: String -> a == b }
    private fun pick(shown: List<String>?, given: List<String>?) = PhoneMedia.pickQueue(shown, given, eq)

    @Test fun nothingGiven() {
        assertEquals(PhoneMedia.QueuePick.SHOWN, pick(listOf("a", "b"), null))
        assertEquals(PhoneMedia.QueuePick.NONE, pick(null, null))
        assertEquals(PhoneMedia.QueuePick.SHOWN, pick(emptyList(), emptyList()))
    }

    // Symfonium shows its queue as of the last song change: right after a hand-over, only the song.
    @Test fun playerShowsNothingYet() {
        val given = (1..100).map { "s$it" }
        assertEquals(PhoneMedia.QueuePick.GIVEN, pick(emptyList(), given))
        assertEquals(PhoneMedia.QueuePick.GIVEN, pick(null, given))
    }

    // It shows 24 after the playing one: the longer list given wins when they agree, even with a few left out.
    @Test fun playerShowsAWindow() {
        val given = (1..100).map { "s$it" }
        assertEquals(PhoneMedia.QueuePick.GIVEN, pick(given.take(24), given))
        assertEquals(PhoneMedia.QueuePick.GIVEN, pick(given.take(30).filterIndexed { i, _ -> i % 5 != 0 }, given))
    }

    // Someone changed the player's queue since: what it shows wins.
    @Test fun playerQueueChanged() {
        val given = (1..100).map { "s$it" }
        assertEquals(PhoneMedia.QueuePick.SHOWN, pick((1..20).map { "other$it" }, given))
        assertEquals(PhoneMedia.QueuePick.SHOWN, pick(given.take(5), given.take(5)))
    }
}
