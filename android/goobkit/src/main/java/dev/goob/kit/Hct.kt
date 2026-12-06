// HCT (hue, chroma, tone): the parts of Material Color Utilities 0.4.0 that paletteFromSeed uses, ported from
// GoobKit's Go port (go/theme/palette.go and mcu_cam16.go), which follows the JavaScript vendored in
// ui/src/lib/mcu (Copyright 2021 Google LLC, Apache-2.0; see that folder's LICENSE).
//
// The JVM never fuses a multiply and an add, and StrictMath's sin, cos and atan2 are fdlibm, the same functions
// V8 uses, so the arithmetic follows the JavaScript closely. pow is StrictMath's (fdlibm) where V8 uses the C
// library's; the two can differ in the last bit, which PaletteTest measures against GoobKit's JavaScript vectors.

package dev.goob.kit

import kotlin.math.abs
import kotlin.math.ceil
import kotlin.math.floor
import kotlin.math.max
import kotlin.math.sqrt

internal object Hct {
    class Value(val hue: Double, val chroma: Double, val tone: Double)

    private fun pow(x: Double, y: Double) = StrictMath.pow(x, y)
    private fun bits(b: Long) = java.lang.Double.longBitsToDouble(b)

    // ViewingConditions.DEFAULT as the exact values the JavaScript computes (copied from mcu_cam16.go).
    private val vcAw = bits(0x403DFB22A1D39E7AL)
    private val vcNbb = bits(0x3FF0454D0BEB0AE3L)
    private val vcNcb = bits(0x3FF0454D0BEB0AE3L)
    private val vcC = bits(0x3FE6147AE147AE14L)
    private val vcNc = bits(0x3FF0000000000000L)
    private val vcFl = bits(0x3FD8DCE150C59E4EL)
    private val vcZ = bits(0x3FFE8BF563B27DD2L)
    private val vcRgbD = doubleArrayOf(bits(0x3FF056BE6E4BF7A2L), bits(0x3FEF8FD53A35EE39L), bits(0x3FEDE30125DA3645L))
    private val vcAlphaK = bits(0x3FEC453E51603F63L)

    // ---------- color_utils / math_utils ----------

    /** JavaScript's Math.round: halves go up. */
    fun jsRound(x: Double): Double {
        val f = floor(x)
        return if (x - f >= 0.5) f + 1 else f
    }

    private val linearizedTable = DoubleArray(256) { i ->
        val n = i / 255.0
        if (n <= 0.040449936) n / 12.92 * 100.0 else pow((n + 0.055) / 1.055, 2.4) * 100.0
    }

    private fun linearized(c: Int) = linearizedTable[c and 255]

    private fun delinearized(component: Double): Int {
        val n = component / 100.0
        val d = if (n <= 0.0031308) n * 12.92 else 1.055 * pow(n, 1.0 / 2.4) - 0.055
        val v = jsRound(d * 255.0)
        return v.coerceIn(0.0, 255.0).toInt()
    }

    private fun labF(t: Double): Double {
        val e = 216.0 / 24389.0
        val kappa = 24389.0 / 27.0
        return if (t > e) pow(t, 1.0 / 3.0) else (kappa * t + 16) / 116
    }

    private fun labInvf(ft: Double): Double {
        val e = 216.0 / 24389.0
        val kappa = 24389.0 / 27.0
        val ft3 = ft * ft * ft
        return if (ft3 > e) ft3 else (116 * ft - 16) / kappa
    }

    private fun argb(r: Int, g: Int, b: Int) = (0xFF shl 24) or ((r and 255) shl 16) or ((g and 255) shl 8) or (b and 255)

    private fun signum(x: Double) = if (x < 0) -1.0 else if (x == 0.0) 0.0 else 1.0

    private fun sanitizeDegrees(d: Double): Double {
        val m = d % 360.0
        return if (m < 0) m + 360.0 else m
    }

    private fun lstarFromArgb(c: Int): Double {
        val y = 0.2126 * linearized(c shr 16) + 0.7152 * linearized(c shr 8) + 0.0722 * linearized(c)
        return 116.0 * labF(y / 100.0) - 16.0
    }

    private fun yFromLstar(l: Double) = 100.0 * labInvf((l + 16.0) / 116.0)

    private fun argbFromLstar(l: Double): Int {
        val c = delinearized(yFromLstar(l))
        return argb(c, c, c)
    }

    private fun argbFromLinrgb(l: DoubleArray) = argb(delinearized(l[0]), delinearized(l[1]), delinearized(l[2]))

    // ---------- CAM16: hue and chroma of a colour ----------

    fun fromInt(c: Int): Value {
        val redL = linearized(c shr 16)
        val greenL = linearized(c shr 8)
        val blueL = linearized(c)
        val x = 0.41233895 * redL + 0.35762064 * greenL + 0.18051042 * blueL
        val y = 0.2126 * redL + 0.7152 * greenL + 0.0722 * blueL
        val z = 0.01932141 * redL + 0.11916382 * greenL + 0.95034478 * blueL
        val rC = 0.401288 * x + 0.650173 * y - 0.051461 * z
        val gC = -0.250268 * x + 1.204414 * y + 0.045854 * z
        val bC = -0.002079 * x + 0.048952 * y + 0.953127 * z
        val rD = vcRgbD[0] * rC
        val gD = vcRgbD[1] * gC
        val bD = vcRgbD[2] * bC
        val rAF = pow(vcFl * abs(rD) / 100.0, 0.42)
        val gAF = pow(vcFl * abs(gD) / 100.0, 0.42)
        val bAF = pow(vcFl * abs(bD) / 100.0, 0.42)
        val rA = signum(rD) * 400.0 * rAF / (rAF + 27.13)
        val gA = signum(gD) * 400.0 * gAF / (gAF + 27.13)
        val bA = signum(bD) * 400.0 * bAF / (bAF + 27.13)
        val a = (11.0 * rA + -12.0 * gA + bA) / 11.0
        val b = (rA + gA - 2.0 * bA) / 9.0
        val u = (20.0 * rA + 20.0 * gA + 21.0 * bA) / 20.0
        val p2 = (40.0 * rA + 20.0 * gA + bA) / 20.0
        val hue = sanitizeDegrees(StrictMath.atan2(b, a) * 180.0 / Math.PI)
        val ac = p2 * vcNbb
        val j = 100.0 * pow(ac / vcAw, vcC * vcZ)
        val huePrime = if (hue < 20.14) hue + 360 else hue
        val eHue = 0.25 * (StrictMath.cos(huePrime * Math.PI / 180.0 + 2.0) + 3.8)
        val p1 = 50000.0 / 13.0 * eHue * vcNc * vcNcb
        val t = p1 * sqrt(a * a + b * b) / (u + 0.305)
        val alpha = pow(t, 0.9) * vcAlphaK
        val chroma = alpha * sqrt(j / 100.0)
        return Value(hue, chroma, lstarFromArgb(c))
    }

    // ---------- HctSolver: the colour at a hue, chroma and tone ----------

    private val scaledDiscountFromLinrgb = arrayOf(
        doubleArrayOf(0.001200833568784504, 0.002389694492170889, 0.0002795742885861124),
        doubleArrayOf(0.0005891086651375999, 0.0029785502573438758, 0.0003270666104008398),
        doubleArrayOf(0.00010146692491640572, 0.0005364214359186694, 0.0032979401770712076),
    )
    private val linrgbFromScaledDiscount = arrayOf(
        doubleArrayOf(1373.2198709594231, -1100.4251190754821, -7.278681089101213),
        doubleArrayOf(-271.815969077903, 559.6580465940733, -32.46047482791194),
        doubleArrayOf(1.9622899599665666, -57.173814538844006, 308.7233197812385),
    )
    private val yFromLinrgb = doubleArrayOf(0.2126, 0.7152, 0.0722)

    private val criticalPlanes = doubleArrayOf(
        0.015176349177441876, 0.045529047532325624, 0.07588174588720938, 0.10623444424209313,
        0.13658714259697685, 0.16693984095186062, 0.19729253930674434, 0.2276452376616281,
        0.2579979360165119, 0.28835063437139563, 0.3188300904430532, 0.350925934958123,
        0.3848314933096426, 0.42057480301049466, 0.458183274052838, 0.4976837250274023,
        0.5391024159806381, 0.5824650784040898, 0.6277969426914107, 0.6751227633498623,
        0.7244668422128921, 0.775853049866786, 0.829304845476233, 0.8848452951698498,
        0.942497089126609, 1.0022825574869039, 1.0642236851973577, 1.1283421258858297,
        1.1946592148522128, 1.2631959812511864, 1.3339731595349034, 1.407011200216447,
        1.4823302800086415, 1.5599503113873272, 1.6398909516233677, 1.7221716113234105,
        1.8068114625156377, 1.8938294463134073, 1.9832442801866852, 2.075074464868551,
        2.1693382909216234, 2.2660538449872063, 2.36523901573795, 2.4669114995532007,
        2.5710888059345764, 2.6777882626779785, 2.7870270208169257, 2.898822059350997,
        3.0131901897720907, 3.1301480604002863, 3.2497121605402226, 3.3718988244681087,
        3.4967242352587946, 3.624204428461639, 3.754355295633311, 3.887192587735158,
        4.022731918402185, 4.160988767090289, 4.301978482107941, 4.445716283538092,
        4.592217266055746, 4.741496401646282, 4.893568542229298, 5.048448422192488,
        5.20615066083972, 5.3666897647573375, 5.5300801301023865, 5.696336044816294,
        5.865471690767354, 6.037501145825082, 6.212438385869475, 6.390297286737924,
        6.571091626112461, 6.7548350853498045, 6.941541251256611, 7.131223617812143,
        7.323895587840543, 7.5195704746346665, 7.7182615035334345, 7.919981813454504,
        8.124744458384042, 8.332562408825165, 8.543448553206703, 8.757415699253682,
        8.974476575321063, 9.194643831691977, 9.417930041841839, 9.644347703669503,
        9.873909240696694, 10.106627003236781, 10.342513269534024, 10.58158024687427,
        10.8238400726681, 11.069304815507364, 11.317986476196008, 11.569896988756009,
        11.825048221409341, 12.083451977536606, 12.345119996613247, 12.610063955123938,
        12.878295467455942, 13.149826086772048, 13.42466730586372, 13.702830557985108,
        13.984327217668513, 14.269168601521828, 14.55736596900856, 14.848930523210871,
        15.143873411576273, 15.44220572664832, 15.743938506781891, 16.04908273684337,
        16.35764934889634, 16.66964922287304, 16.985093187232053, 17.30399201960269,
        17.62635644741625, 17.95219714852476, 18.281524751807332, 18.614349837764564,
        18.95068293910138, 19.290534541298456, 19.633915083172692, 19.98083495742689,
        20.331304511189067, 20.685334046541502, 21.042933821039977, 21.404114048223256,
        21.76888489811322, 22.137256497705877, 22.50923893145328, 22.884842241736916,
        23.264076429332462, 23.6469514538663, 24.033477234264016, 24.42366364919083,
        24.817520537484558, 25.21505769858089, 25.61628489293138, 26.021211842414342,
        26.429848230738664, 26.842203703840827, 27.258287870275353, 27.678110301598522,
        28.10168053274597, 28.529008062403893, 28.96010235337422, 29.39497283293396,
        29.83362889318845, 30.276079891419332, 30.722335150426627, 31.172403958865512,
        31.62629557157785, 32.08401920991837, 32.54558406207592, 33.010999283389665,
        33.4802739966603, 33.953417292456834, 34.430438229418264, 34.911345834551085,
        35.39614910352207, 35.88485700094671, 36.37747846067349, 36.87402238606382,
        37.37449765026789, 37.87891309649659, 38.38727753828926, 38.89959975977785,
        39.41588851594697, 39.93615253289054, 40.460400508064545, 40.98864111053629,
        41.520882981230194, 42.05713473317016, 42.597404951718396, 43.141702194811224,
        43.6900349931913, 44.24241185063697, 44.798841244188324, 45.35933162437017,
        45.92389141541209, 46.49252901546552, 47.065252796817916, 47.64207110610409,
        48.22299226451468, 48.808024568002054, 49.3971762874833, 49.9904556690408,
        50.587870934119984, 51.189430279724725, 51.79514187861014, 52.40501387947288,
        53.0190544071392, 53.637271562750364, 54.259673423945976, 54.88626804504493,
        55.517063457223934, 56.15206766869424, 56.79128866487574, 57.43473440856916,
        58.08241284012621, 58.734331877617365, 59.39049941699807, 60.05092333227251,
        60.715611475655585, 61.38457167773311, 62.057811747619894, 62.7353394731159,
        63.417162620860914, 64.10328893648692, 64.79372614476921, 65.48848194977529,
        66.18756403501224, 66.89098006357258, 67.59873767827808, 68.31084450182222,
        69.02730813691093, 69.74813616640164, 70.47333615344107, 71.20291564160104,
        71.93688215501312, 72.67524319850172, 73.41800625771542, 74.16517879925733,
        74.9167682708136, 75.67278210128072, 76.43322770089146, 77.1981124613393,
        77.96744375590167, 78.74122893956174, 79.51947534912904, 80.30219030335869,
        81.08938110306934, 81.88105503125999, 82.67721935322541, 83.4778813166706,
        84.28304815182372, 85.09272707154808, 85.90692527145302, 86.72564993000343,
        87.54890820862819, 88.3767072518277, 89.2090541872801, 90.04595612594655,
        90.88742016217518, 91.73345337380438, 92.58406282226491, 93.43925555268066,
        94.29903859396902, 95.16341895893969, 96.03240364439274, 96.9059996312159,
        97.78421388448044, 98.6670533535366, 99.55452497210776,
    )

    private fun mul(row: DoubleArray, m: Array<DoubleArray>) = doubleArrayOf(
        row[0] * m[0][0] + row[1] * m[0][1] + row[2] * m[0][2],
        row[0] * m[1][0] + row[1] * m[1][1] + row[2] * m[1][2],
        row[0] * m[2][0] + row[1] * m[2][1] + row[2] * m[2][2],
    )

    private fun sanitizeRadians(a: Double) = (a + Math.PI * 8) % (Math.PI * 2)

    private fun trueDelinearized(c: Double): Double {
        val n = c / 100.0
        val d = if (n <= 0.0031308) n * 12.92 else 1.055 * pow(n, 1.0 / 2.4) - 0.055
        return d * 255.0
    }

    private fun chromaticAdaptation(c: Double): Double {
        val af = pow(abs(c), 0.42)
        return signum(c) * 400.0 * af / (af + 27.13)
    }

    private fun hueOf(linrgb: DoubleArray): Double {
        val sd = mul(linrgb, scaledDiscountFromLinrgb)
        val rA = chromaticAdaptation(sd[0])
        val gA = chromaticAdaptation(sd[1])
        val bA = chromaticAdaptation(sd[2])
        val a = (11.0 * rA + -12.0 * gA + bA) / 11.0
        val b = (rA + gA - 2.0 * bA) / 9.0
        return StrictMath.atan2(b, a)
    }

    private fun inCyclicOrder(a: Double, b: Double, c: Double) = sanitizeRadians(b - a) < sanitizeRadians(c - a)

    private fun lerpPoint(s: DoubleArray, t: Double, g: DoubleArray) =
        doubleArrayOf(s[0] + (g[0] - s[0]) * t, s[1] + (g[1] - s[1]) * t, s[2] + (g[2] - s[2]) * t)

    private fun setCoordinate(s: DoubleArray, coord: Double, t: DoubleArray, axis: Int) =
        lerpPoint(s, (coord - s[axis]) / (t[axis] - s[axis]), t)

    private fun bounded(x: Double) = x in 0.0..100.0

    private fun nthVertex(y: Double, n: Int): DoubleArray? {
        val (kR, kG, kB) = Triple(yFromLinrgb[0], yFromLinrgb[1], yFromLinrgb[2])
        val coordA = if (n % 4 <= 1) 0.0 else 100.0
        val coordB = if (n % 2 == 0) 0.0 else 100.0
        return when {
            n < 4 -> { val r = (y - coordA * kG - coordB * kB) / kR; if (bounded(r)) doubleArrayOf(r, coordA, coordB) else null }
            n < 8 -> { val g = (y - coordB * kR - coordA * kB) / kG; if (bounded(g)) doubleArrayOf(coordB, g, coordA) else null }
            else -> { val b = (y - coordA * kR - coordB * kG) / kB; if (bounded(b)) doubleArrayOf(coordA, coordB, b) else null }
        }
    }

    private fun bisectToSegment(y: Double, targetHue: Double): Pair<DoubleArray, DoubleArray> {
        var left = doubleArrayOf(-1.0, -1.0, -1.0)
        var right = left
        var leftHue = 0.0
        var rightHue = 0.0
        var initialized = false
        var uncut = true
        for (n in 0 until 12) {
            val mid = nthVertex(y, n) ?: continue
            val midHue = hueOf(mid)
            if (!initialized) {
                left = mid; right = mid; leftHue = midHue; rightHue = midHue; initialized = true
                continue
            }
            if (uncut || inCyclicOrder(leftHue, midHue, rightHue)) {
                uncut = false
                if (inCyclicOrder(leftHue, targetHue, midHue)) { right = mid; rightHue = midHue } else { left = mid; leftHue = midHue }
            }
        }
        return left to right
    }

    private fun bisectToLimit(y: Double, targetHue: Double): DoubleArray {
        var (left, right) = bisectToSegment(y, targetHue)
        var leftHue = hueOf(left)
        for (axis in 0 until 3) {
            if (left[axis] == right[axis]) continue
            var lPlane: Double
            var rPlane: Double
            if (left[axis] < right[axis]) {
                lPlane = floor(trueDelinearized(left[axis]) - 0.5)
                rPlane = ceil(trueDelinearized(right[axis]) - 0.5)
            } else {
                lPlane = ceil(trueDelinearized(left[axis]) - 0.5)
                rPlane = floor(trueDelinearized(right[axis]) - 0.5)
            }
            for (i in 0 until 8) {
                if (abs(rPlane - lPlane) <= 1) break
                val mPlane = floor((lPlane + rPlane) / 2.0)
                val mid = setCoordinate(left, criticalPlanes[mPlane.toInt()], right, axis)
                val midHue = hueOf(mid)
                if (inCyclicOrder(leftHue, targetHue, midHue)) { right = mid; rPlane = mPlane } else { left = mid; leftHue = midHue; lPlane = mPlane }
            }
        }
        return doubleArrayOf((left[0] + right[0]) / 2, (left[1] + right[1]) / 2, (left[2] + right[2]) / 2)
    }

    private fun inverseChromaticAdaptation(adapted: Double): Double {
        val a = abs(adapted)
        val base = max(0.0, 27.13 * a / (400.0 - a))
        return signum(adapted) * pow(base, 1.0 / 0.42)
    }

    private fun findResultByJ(hueRadians: Double, chroma: Double, y: Double): Int {
        var j = sqrt(y) * 11.0
        val tInnerCoeff = 1 / vcAlphaK
        val eHue = 0.25 * (StrictMath.cos(hueRadians + 2.0) + 3.8)
        val p1 = eHue * (50000.0 / 13.0) * vcNc * vcNcb
        val hSin = StrictMath.sin(hueRadians)
        val hCos = StrictMath.cos(hueRadians)
        for (round in 0 until 5) {
            val jN = j / 100.0
            val alpha = if (chroma == 0.0 || j == 0.0) 0.0 else chroma / sqrt(jN)
            val t = pow(alpha * tInnerCoeff, 1.0 / 0.9)
            val ac = vcAw * pow(jN, 1.0 / vcC / vcZ)
            val p2 = ac / vcNbb
            val gamma = 23.0 * (p2 + 0.305) * t / (23.0 * p1 + 11 * t * hCos + 108.0 * t * hSin)
            val a = gamma * hCos
            val b = gamma * hSin
            val rA = (460.0 * p2 + 451.0 * a + 288.0 * b) / 1403.0
            val gA = (460.0 * p2 - 891.0 * a - 261.0 * b) / 1403.0
            val bA = (460.0 * p2 - 220.0 * a - 6300.0 * b) / 1403.0
            val lin = mul(doubleArrayOf(inverseChromaticAdaptation(rA), inverseChromaticAdaptation(gA), inverseChromaticAdaptation(bA)),
                linrgbFromScaledDiscount)
            if (lin[0] < 0 || lin[1] < 0 || lin[2] < 0) return 0
            val fnj = yFromLinrgb[0] * lin[0] + yFromLinrgb[1] * lin[1] + yFromLinrgb[2] * lin[2]
            if (fnj <= 0) return 0
            if (round == 4 || abs(fnj - y) < 0.002) {
                if (lin[0] > 100.01 || lin[1] > 100.01 || lin[2] > 100.01) return 0
                return argbFromLinrgb(lin)
            }
            j -= (fnj - y) * j / (2 * fnj)
        }
        return 0
    }

    /** Hct.from(hue, chroma, tone).toInt(): the sRGB colour nearest to it. */
    fun solve(hueDegrees: Double, chroma: Double, lstar: Double): Int {
        if (chroma < 0.0001 || lstar < 0.0001 || lstar > 99.9999) return argbFromLstar(lstar)
        val hue = sanitizeDegrees(hueDegrees)
        val hueRadians = hue / 180 * Math.PI
        val y = yFromLstar(lstar)
        val exact = findResultByJ(hueRadians, chroma, y)
        if (exact != 0) return exact
        return argbFromLinrgb(bisectToLimit(y, hueRadians))
    }
}
