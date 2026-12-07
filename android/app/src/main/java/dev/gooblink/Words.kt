package dev.gooblink

import java.util.Locale
import kotlin.math.ceil
import kotlin.math.exp

/**
 * A transfer in words, the same as the computer says it (`internal/files/words.go`, `frontend/src/lib/transfer.js`;
 * `WordsTest` has the same cases): "Sending photo.jpg (2 of 5)", "120 MB of 1.4 GB · about 3 min left".
 */
object TransferWords {
    /** "512 KB", "3.2 MB", "1.4 GB". */
    fun bytes(n: Long): String {
        fun one(f: Double, unit: String) = String.format(Locale.ROOT, "%.1f", f).removeSuffix(".0") + " " + unit
        return when {
            n >= 1L shl 30 -> one(n.toDouble() / (1L shl 30), "GB")
            n >= 1L shl 20 -> one(n.toDouble() / (1L shl 20), "MB")
            n >= 1L shl 10 -> "${n shr 10} KB"
            else -> "$n bytes"
        }
    }

    /** "" with no estimate yet (< 0), "a few seconds left", "about 25 s left", "about 3 min left", "about 1 h 20 min left". */
    fun timeLeft(seconds: Int): String {
        if (seconds < 0) return ""
        if (seconds < 10) return "a few seconds left"
        val s = Math.round(seconds / 5.0).toInt() * 5
        if (s < 60) return "about $s s left"
        val m = Math.round(seconds / 60.0).toInt()
        if (m < 60) return "about ${maxOf(m, 1)} min left"
        return if (m % 60 == 0) "about ${m / 60} h left" else "about ${m / 60} h ${m % 60} min left"
    }

    fun label(name: String, sending: Boolean, index: Int, count: Int): String =
        (if (sending) "Sending " else "Receiving ") + name + if (count > 1) " (${maxOf(1, index)} of $count)" else ""

    fun detail(bytes: Long, total: Long, secondsLeft: Int, short: Boolean = false): String =
        listOfNotNull(
            if (!short && total > 0) "${bytes(bytes)} of ${bytes(total)}" else null,
            timeLeft(secondsLeft).ifEmpty { null },
        ).joinToString(" · ")
}

/**
 * Files sent together (several shared at once, several sent from the computer), followed as one: which file of how
 * many, the bytes of them all, one time left from a smoothed speed (as the computer's `internal/files/batch.go`:
 * an exponential average over about 3 s, and a figure that rises only when the speed has really dropped). Times
 * are in milliseconds, passed in so tests can drive them.
 */
class Batch(val id: String, val sending: Boolean, var of: Int, private val began: Long) {
    class File(val name: String, val n: Int, val size: Long) { var moved = 0L; var over = false }

    data class Now(val name: String, val index: Int, val count: Int, val bytes: Long, val total: Long, val fraction: Float, val secondsLeft: Int)

    val files = LinkedHashMap<String, File>()
    var ended = 0
    var cancelled = false
    var byComputer = false
    private var at = 0L
    private var movedAt = 0L
    private var rate = 0.0
    var left = -1; private set

    fun now(t: Long): Now {
        val count = maxOf(of, files.size)
        var bytes = 0L; var total = 0L; var name = ""
        for (f in files.values.sortedBy { it.n }) {
            if (f.size > 0) { total += f.size; bytes += minOf(f.moved, f.size) } else bytes += f.moved
            if (name.isEmpty() && !f.over) name = f.name
        }
        if (name.isEmpty()) name = files.values.lastOrNull()?.name.orEmpty()
        val fraction = if (total > 0) minOf(1f, bytes.toFloat() / total) else if (count > 0) ended.toFloat() / count else 0f
        estimate(t, bytes, total)
        return Now(name, minOf(ended + 1, count), count, bytes, total, fraction, left)
    }

    private fun estimate(t: Long, moved: Long, total: Long) {
        if (total <= 0 || moved <= 0) return
        if (at == 0L) {
            if (t - began < 1000) return
            rate = moved / ((t - began) / 1000.0)
        } else if (t > at) {
            val dt = (t - at) / 1000.0
            rate += ((moved - movedAt) / dt - rate) * (1 - exp(-dt / 3))
        }
        at = t; movedAt = moved
        if (rate <= 0) return
        val l = ceil((total - moved) / rate).toInt()
        if (left >= 0 && l > left && l < left * 1.2 + 3) return
        left = l
    }

    val done get() = files.values.all { it.over } && (ended >= of || cancelled)
}
