package dev.gooblink

import android.content.ComponentName
import android.util.Log
import com.nothing.ketchum.Glyph
import com.nothing.ketchum.GlyphMatrixManager
import kotlin.math.PI
import kotlin.math.abs
import kotlin.math.atan2
import kotlin.math.hypot

/**
 * A file's progress on the Glyph Matrix on the back of a Nothing phone (13x13 with the corners cut off): a ring
 * that fills clockwise from the top, then the whole ring for a moment when the file is through. Drawn only while
 * a file crosses, and given back afterwards, so whatever else uses the matrix has it the rest of the time.
 */
object GlyphProgress {
    private const val N = 13
    private val half = intArrayOf(2, 4, 5, 5, 6, 6, 6, 6, 6, 5, 5, 4, 2)
    private val mask = BooleanArray(N * N) { i -> abs(i % N - 6) <= half[i / N] }
    private val rad = FloatArray(N * N) { i -> hypot((i % N - 6).toFloat(), (i / N - 6).toFloat()) }
    /** 0 at the top, growing clockwise to 1. */
    private val turn = FloatArray(N * N) { i ->
        val a = atan2((i % N - 6).toFloat(), -(i / N - 6).toFloat())
        ((if (a < 0) a + 2 * PI.toFloat() else a) / (2 * PI.toFloat()))
    }

    private var mgr: GlyphMatrixManager? = null
    @Volatile private var ready = false
    private var drawing = false
    private val close = Runnable { try { mgr?.closeAppMatrix() } catch (_: Throwable) {}; drawing = false }

    private val here get() = android.os.Build.MANUFACTURER.equals("Nothing", ignoreCase = true) && Bridge.store.glyph

    private fun connect() {
        if (mgr != null) return
        try {
            val m = GlyphMatrixManager.getInstance(Bridge.app)
            mgr = m
            m.init(object : GlyphMatrixManager.Callback {
                override fun onServiceConnected(name: ComponentName?) { ready = try { m.register(Glyph.DEVICE_25111p) } catch (_: Throwable) { false } }
                override fun onServiceDisconnected(name: ComponentName?) { ready = false }
            })
        } catch (e: Throwable) { Log.w("GoobLink", "glyph: $e"); mgr = null }
    }

    private fun draw(fraction: Float) {
        val frame = IntArray(N * N)
        for (i in frame.indices) {
            if (!mask[i] || rad[i] < 4.3f) continue
            frame[i] = if (turn[i] <= fraction) 3000 else 160
        }
        try { mgr?.setAppMatrixFrame(frame) } catch (e: Throwable) { Log.w("GoobLink", "glyph frame: $e") }
    }

    fun show(fraction: Float) {
        if (!here) return
        Bridge.h.post {
            connect()
            if (!ready) return@post
            Bridge.h.removeCallbacks(close)
            drawing = true
            draw(fraction.coerceIn(0f, 1f))
        }
    }

    /** The file is through (or given up): the full ring for a moment, then the matrix is let go. */
    fun end() {
        Bridge.h.post {
            if (!drawing) return@post
            draw(1f)
            Bridge.h.removeCallbacks(close)
            Bridge.h.postDelayed(close, 1500)
        }
    }
}
