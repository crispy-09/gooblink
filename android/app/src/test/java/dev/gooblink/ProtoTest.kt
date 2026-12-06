package dev.gooblink

import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertThrows
import org.junit.Test

/** The same vectors are checked on the Mac in mac/Tests/BridgeCoreTests: both sides must agree byte for byte. */
class ProtoTest {
    private fun hex(s: String) = s.chunked(2).map { it.toInt(16).toByte() }.toByteArray()
    private fun ByteArray.hex() = joinToString("") { "%02x".format(it) }

    @Test fun hkdfMatchesRfc5869() {
        // RFC 5869 test case 1, with the info as text
        val okm = Crypto.hkdf(hex("0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b"), hex("000102030405060708090a0b0c"), "gooblink", 42)
        assertEquals(Vectors.HKDF, okm.hex())
    }

    @Test fun sessionVector() {
        val ltk = ByteArray(32) { it.toByte() }
        val nm = ByteArray(16) { (0xa0 + it).toByte() }
        val np = ByteArray(16) { (0xb0 + it).toByte() }
        val (m2p, p2m) = Crypto.sessionKeys(ltk, nm, np)
        assertEquals(Vectors.M2P, m2p.hex())
        assertEquals(Vectors.P2M, p2m.hex())
        val s = Sealer(m2p)
        assertEquals(Vectors.SEALED_0, s.seal("""{"t":"hi"}""".toByteArray()).hex())
        assertEquals(Vectors.SEALED_1, s.seal("""{"t":"hi"}""".toByteArray()).hex())
        val o = Sealer(m2p)
        assertEquals("""{"t":"hi"}""", String(o.open(hex(Vectors.SEALED_0))))
        assertEquals("""{"t":"hi"}""", String(o.open(hex(Vectors.SEALED_1))))
    }

    @Test fun replayedMessageIsRejected() {
        val key = ByteArray(32) { 7 }
        val sealed = Sealer(key).seal("x".toByteArray())
        val o = Sealer(key)
        o.open(sealed)
        assertThrows(Exception::class.java) { o.open(sealed) }
    }

    @Test fun pairingAgrees() {
        val mac = Crypto.newKeyPair(); val phone = Crypto.newKeyPair()
        val mp = Crypto.publicBytes(mac); val pp = Crypto.publicBytes(phone)
        assertEquals(65, mp.size)
        val a = Crypto.ecdh(mac, pp); val b = Crypto.ecdh(phone, mp)
        assertArrayEquals(a, b)
        assertEquals(Crypto.pairCode(a, mp, pp), Crypto.pairCode(b, mp, pp))
        assertEquals(6, Crypto.pairCode(a, mp, pp).length)
        assertArrayEquals(Crypto.longTermKey(a, mp, pp), Crypto.longTermKey(b, mp, pp))
    }

    @Test fun pairCodeVector() {
        val shared = ByteArray(32) { (it * 3).toByte() }
        val mp = ByteArray(65) { 1 }; val pp = ByteArray(65) { 2 }
        assertEquals(Vectors.CODE, Crypto.pairCode(shared, mp, pp))
        assertEquals(Vectors.LTK, Crypto.longTermKey(shared, mp, pp).hex())
    }

    @Test fun framesSurviveAnyCut() {
        val a = Proto.frame(Proto.DATA, ByteArray(300) { it.toByte() })
        val b = Proto.frame(Proto.HELLO, ByteArray(16) { 9 })
        val stream = a + b
        for (cut in listOf(1, 3, 20, 182, 509)) {
            val f = Framer()
            val got = stream.toList().chunked(cut).flatMap { f.feed(it.toByteArray()) }
            assertEquals(2, got.size)
            assertEquals(Proto.DATA, got[0].first); assertEquals(300, got[0].second.size)
            assertEquals(Proto.HELLO, got[1].first); assertArrayEquals(ByteArray(16) { 9 }, got[1].second)
        }
    }

    @Test fun oversizedFrameIsRefused() {
        assertThrows(Exception::class.java) { Framer().feed(hex("7fffffff00")) }
    }
}
