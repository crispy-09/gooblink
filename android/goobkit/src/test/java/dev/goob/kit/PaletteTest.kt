package dev.goob.kit

import org.junit.Assert.assertTrue
import org.junit.Test

/** PaletteFromSeed against the JavaScript paletteFromSeed (GoobKit's go/theme/testdata/derived_vectors.json). */
class PaletteTest {
    private class Vector(val seed: String, val tint: Boolean, val la: String, val lt: String, val da: String, val dt: String)

    private fun vectors(): List<Vector> {
        val text = javaClass.classLoader!!.getResource("derived_vectors.json")!!.readText()
        val re = Regex(""""seed":"(#\w{6})","tint":(true|false),"light":\{"accent":"(#\w{6})","accentText":"(#\w{6})"},"dark":\{"accent":"(#\w{6})","accentText":"(#\w{6})"}""")
        return re.findAll(text).map { m -> m.groupValues.let { Vector(it[1], it[2] == "true", it[3], it[4], it[5], it[6]) } }.toList()
    }

    private fun hex(c: Int) = "#%06x".format(c and 0xFFFFFF)

    @Test
    fun matchesJavaScript() {
        val vs = vectors()
        assertTrue("only ${vs.size} vectors", vs.size >= 600)
        val bad = vs.filter { v ->
            val p = PaletteFromSeed.of(v.seed.substring(1).toLong(16).toInt(), v.tint)
            listOf(hex(p.light.accent), hex(p.light.accentText), hex(p.dark.accent), hex(p.dark.accentText)) != listOf(v.la, v.lt, v.da, v.dt)
        }
        bad.take(5).forEach { v ->
            val p = PaletteFromSeed.of(v.seed.substring(1).toLong(16).toInt(), v.tint)
            println("${v.seed} ${v.tint}: ${hex(p.light.accent)} ${hex(p.light.accentText)} ${hex(p.dark.accent)} ${hex(p.dark.accentText)} vs ${v.la} ${v.lt} ${v.da} ${v.dt}")
        }
        assertTrue("${bad.size} of ${vs.size} differ from the JavaScript", bad.isEmpty())
    }

    /** Every theme made from any seed keeps the contrast minimums that matter most on the phone. */
    @Test
    fun contrastHoldsAroundTheWheel() {
        for (hue in 0 until 360 step 15) for (seed in listOf(Hct.solve(hue.toDouble(), 60.0, 50.0), Hct.solve(hue.toDouble(), 10.0, 80.0))) {
            val p = PaletteFromSeed.of(seed)
            for (r in listOf(p.light, p.dark)) {
                assertTrue(PaletteFromSeed.contrast(0xFFFFFFFF.toInt(), r.accent) >= 4.5)
                for (g in listOf(r.bg, r.surface, r.raised)) assertTrue(PaletteFromSeed.contrast(r.accentText, g) >= 4.5)
            }
        }
    }
}
