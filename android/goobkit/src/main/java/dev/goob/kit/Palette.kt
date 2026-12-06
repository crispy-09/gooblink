// Seed colour → the GoobKit colours a theme changes, for light and dark: a port of paletteFromSeed in GoobKit's
// ui/src/lib/palette.js (contracts/theme.md, "From seed to colours"). The accent keeps the seed's hue and chroma at
// the tone where it meets GoobKit's contrast minimums; with `tint` the neutral backgrounds take the seed's hue at a
// very low chroma at their usual lightness. Every candidate is checked against the same pairs as the JavaScript.
// Colours are 0xAARRGGBB ints; PaletteTest compares the results with vectors made by the JavaScript.

package dev.goob.kit

import kotlin.math.max
import kotlin.math.min

/** The roles a palette sets, by GoobKit token name: accent, accent-text, bg, surface, raised, separator, fill, field. */
data class SeedRoles(
    val accent: Int, val accentText: Int,
    val bg: Int, val surface: Int, val raised: Int, val separator: Int, val fill: Int, val field: Int,
)

data class SeedPalette(val seed: Int, val light: SeedRoles, val dark: SeedRoles)

object PaletteFromSeed {
    // ---------- contrast.js ----------

    private fun ch(c: Int, shift: Int) = ((c shr shift) and 255) / 255.0
    private fun rgb(c: Int) = doubleArrayOf(ch(c, 16), ch(c, 8), ch(c, 0))

    private fun hex(v: DoubleArray): Int {
        val p = v.map { Hct.jsRound(it.coerceIn(0.0, 255.0)).toInt() }
        return (0xFF shl 24) or (p[0] shl 16) or (p[1] shl 8) or p[2]
    }

    private fun luminance(c: Int): Double {
        val l = rgb(c).map { if (it <= 0.03928) it / 12.92 else StrictMath.pow((it + 0.055) / 1.055, 2.4) }
        return 0.2126 * l[0] + 0.7152 * l[1] + 0.0722 * l[2]
    }

    /** WCAG 2 contrast ratio, 1–21. */
    fun contrast(a: Int, b: Int): Double {
        val x = luminance(a)
        val y = luminance(b)
        return (max(x, y) + 0.05) / (min(x, y) + 0.05)
    }

    private class Overlay(val r: Double, val g: Double, val b: Double, val a: Double)

    private fun over(o: Overlay, ground: Int): Int {
        val g = rgb(ground)
        val ov = doubleArrayOf(o.r, o.g, o.b)
        return hex(DoubleArray(3) { g[it] * 255 * (1 - o.a) + ov[it] * o.a })
    }

    /** color-mix(in srgb, c p%, #000). */
    fun darken(c: Int, p: Double): Int = hex(rgb(c).map { it * 255 * p / 100 }.toDoubleArray())

    /** color-mix(in srgb, a p%, b). */
    fun mix(a: Int, b: Int, p: Double): Int {
        val x = rgb(a)
        val y = rgb(b)
        return hex(DoubleArray(3) { (x[it] * p + y[it] * (100 - p)) * 2.55 })
    }

    // ---------- palette.js ----------

    private const val WHITE = 0xFFFFFFFF.toInt()
    private const val HOVER = 90.0
    private const val ACTIVE = 82.0

    /** The fixed colours of tokens.css the checks need (keep equal to GoobTokens.kt). */
    private class Theme(
        var bg: Int, var surface: Int, var raised: Int, var separator: Int, var fill: Int, var field: Int,
        val hover: Overlay, val text: Int, val text2: Int, val placeholder: Int, val switchOff: Int,
        var accent: Int, var accentText: Int,
    ) {
        fun copy() = Theme(bg, surface, raised, separator, fill, field, hover, text, text2, placeholder, switchOff, accent, accentText)
        val grounds get() = intArrayOf(bg, surface, raised)
        fun neutrals() = intArrayOf(bg, surface, raised, separator, fill, field)
        fun setNeutrals(n: IntArray) { bg = n[0]; surface = n[1]; raised = n[2]; separator = n[3]; fill = n[4]; field = n[5] }
    }

    private fun c(v: Long) = v.toInt()
    private fun baseLight() = Theme(
        c(0xFFFFFFFF), c(0xFFF2F2F4), c(0xFFFFFFFF), c(0xFFDEDEE2), c(0xFFE9E9EB), c(0xFFFFFFFF),
        Overlay(0.0, 0.0, 0.0, 0.045), c(0xFF1C1C1E), c(0xFF646469), c(0xFF67676C), c(0xFF8A8A8E),
        c(0xFF006FF0), c(0xFF0062D5),
    )
    private fun baseDark() = Theme(
        c(0xFF1E1E1E), c(0xFF262628), c(0xFF2C2C2E), c(0xFF38383A), c(0xFF3B3B3D), c(0xFF2C2C2E),
        Overlay(255.0, 255.0, 255.0, 0.06), c(0xFFF5F5F7), c(0xFFAAAAAF), c(0xFFA3A3A7), c(0xFF76767A),
        c(0xFF006FF0), c(0xFF58A6FF),
    )

    /** check(v).length === 0: every contrast rule holds. */
    private fun passes(v: Theme): Boolean {
        fun need(fg: Int, bg: Int, m: Double) = contrast(fg, bg) >= m
        val hovered = v.grounds.map { over(v.hover, it) }
        for (f in intArrayOf(v.accent, darken(v.accent, HOVER), darken(v.accent, ACTIVE))) if (!need(WHITE, f, 4.5)) return false
        for (g in v.grounds) if (!need(v.accent, g, 3.0)) return false
        for (g in v.grounds.toList() + hovered) if (!need(v.accentText, g, 4.5)) return false
        for (t in intArrayOf(v.text, v.text2)) for (g in intArrayOf(v.bg, v.surface, v.raised, v.fill, v.field)) if (!need(t, g, 4.5)) return false
        for (g in intArrayOf(v.field, v.bg, v.surface, v.raised)) if (!need(v.placeholder, g, 4.5)) return false
        for (g in hovered) if (!need(v.placeholder, g, 4.5) || !need(v.text2, g, 4.5)) return false
        for (g in v.grounds) if (!need(v.switchOff, g, 3.0)) return false
        return need(v.text, mix(v.accent, v.bg, 12.0), 4.5) && need(v.accentText, mix(v.accent, v.fill, 18.0), 3.0)
    }

    private fun range(from: Double, to: Double, step: Double): List<Double> {
        val out = ArrayList<Double>()
        var t = from
        if (from >= to) while (t >= to) { out.add(t); t -= step } else while (t <= to) { out.add(t); t += step }
        return out
    }

    private fun find(hue: Double, chroma: Double, tones: List<Double>, ok: (Int) -> Boolean): Int? {
        for (cr in doubleArrayOf(chroma, chroma * 0.75, chroma * 0.5, chroma * 0.25, 0.0)) {
            for (t in tones) {
                val h = Hct.solve(hue, cr, t)
                if (ok(h)) return h
            }
        }
        return null
    }

    private fun tinted(base: Theme, light: Boolean, hue: Double, chroma: Double): IntArray {
        val out = base.neutrals().map { Hct.solve(hue, chroma, Hct.fromInt(it).tone) }.toIntArray()
        if (light) out[0] = mix(out[1], WHITE, 30.0)
        return out
    }

    private fun forTheme(light: Boolean, seed: Int, tint: Boolean): SeedRoles {
        val base = if (light) baseLight() else baseDark()
        val s = Hct.fromInt(seed)
        val v = base.copy()
        if (tint && s.chroma >= 4) {
            val nc = min(s.chroma / 10, 4.0)
            for (cr in doubleArrayOf(nc, nc / 2)) {
                val t = v.copy().apply { setNeutrals(tinted(base, light, s.hue, cr)) }
                if (passes(t)) { v.setNeutrals(t.neutrals()); break }
            }
        }
        val accentOk = { h: Int ->
            contrast(WHITE, h) >= 4.5 &&
                contrast(WHITE, darken(h, HOVER)) >= 4.5 && contrast(WHITE, darken(h, ACTIVE)) >= 4.5 &&
                v.grounds.all { contrast(h, it) >= 3 } &&
                contrast(v.text, mix(h, v.bg, 12.0)) >= 4.5
        }
        val accentTones = if (light) range(min(50.0, max(30.0, s.tone)), 15.0, 0.25) else range(51.0, 45.0, 0.05)
        v.accent = find(s.hue, s.chroma, accentTones, accentOk) ?: base.accent
        val textTones = if (light) range(min(46.0, max(25.0, s.tone)), 5.0, 0.25) else range(max(72.0, min(85.0, s.tone)), 99.0, 0.25)
        // Light text on dark backgrounds glares when fully saturated: its chroma is held to 48.
        val textChroma = if (light) s.chroma else min(s.chroma, 48.0)
        v.accentText = find(s.hue, textChroma, textTones) { h -> passes(v.copy().apply { accentText = h }) } ?: base.accentText
        return SeedRoles(v.accent, v.accentText, v.bg, v.surface, v.raised, v.separator, v.fill, v.field)
    }

    /** The colours for a seed (0xAARRGGBB; alpha ignored), light and dark. `tint = false` leaves the backgrounds alone. */
    fun of(seed: Int, tint: Boolean = true): SeedPalette {
        val s = seed or (0xFF shl 24)
        return SeedPalette(s, forTheme(true, s, tint), forTheme(false, s, tint))
    }
}
