package dev.gooblink

import java.io.ByteArrayOutputStream
import java.math.BigInteger
import java.nio.ByteBuffer
import java.security.AlgorithmParameters
import java.security.KeyFactory
import java.security.KeyPair
import java.security.KeyPairGenerator
import java.security.MessageDigest
import java.security.SecureRandom
import java.security.interfaces.ECPublicKey
import java.security.spec.ECGenParameterSpec
import java.security.spec.ECParameterSpec
import java.security.spec.ECPoint
import java.security.spec.ECPublicKeySpec
import java.util.UUID
import javax.crypto.Cipher
import javax.crypto.KeyAgreement
import javax.crypto.Mac
import javax.crypto.spec.GCMParameterSpec
import javax.crypto.spec.SecretKeySpec

/**
 * The wire format shared with the Mac app (mac/Sources/BridgeCore/Proto.swift). See PROTOCOL.md.
 *
 * A frame is `[length: 4 bytes BE][type: 1 byte][body]`, cut into pieces that fit one BLE packet.
 */
object Proto {
    val SERVICE: UUID = UUID.fromString("fa0672b9-cf33-4a0f-a42c-19be6ff008da")
    /** Mac writes here. */
    val RX: UUID = UUID.fromString("fa0672b9-cf33-4a0f-a42c-19be6ff008db")
    /** Phone notifies here. */
    val TX: UUID = UUID.fromString("fa0672b9-cf33-4a0f-a42c-19be6ff008dc")
    val CCCD: UUID = UUID.fromString("00002902-0000-1000-8000-00805f9b34fb")

    const val HELLO = 1          // Mac → phone: nonce (16)
    const val HELLO_ACK = 2      // phone → Mac: nonce (16)
    const val PAIR_COMMIT = 3    // Mac → phone: SHA-256 of the Mac's public key
    const val PAIR_KEY = 4       // phone → Mac: phone's public key (65)
    const val PAIR_REVEAL = 5    // Mac → phone: Mac's public key (65)
    const val DATA = 16          // either way: AES-GCM sealed JSON
    const val ERR = 17           // phone → Mac: one byte, see below

    const val ERR_NOT_PAIRING = 1
    const val ERR_NOT_PAIRED = 2
    const val ERR_BAD_KEY = 3

    const val MAX_FRAME = 1 shl 20

    fun frame(type: Int, body: ByteArray): ByteArray =
        ByteBuffer.allocate(5 + body.size).putInt(body.size + 1).put(type.toByte()).put(body).array()
}

/** Puts the pieces of the byte stream back together into frames. */
class Framer {
    private val buf = ByteArrayOutputStream()

    fun reset() = buf.reset()

    /** Returns the frames completed by this piece as (type, body). Throws on a frame that is too large. */
    fun feed(piece: ByteArray): List<Pair<Int, ByteArray>> {
        buf.write(piece)
        val out = ArrayList<Pair<Int, ByteArray>>()
        var all = buf.toByteArray()
        var at = 0
        while (all.size - at >= 4) {
            val len = ByteBuffer.wrap(all, at, 4).int
            if (len < 1 || len > Proto.MAX_FRAME) { buf.reset(); throw IllegalStateException("bad frame length $len") }
            if (all.size - at - 4 < len) break
            out.add((all[at + 4].toInt() and 0xff) to all.copyOfRange(at + 5, at + 4 + len))
            at += 4 + len
        }
        if (at > 0) {
            all = all.copyOfRange(at, all.size)
            buf.reset(); buf.write(all)
        }
        return out
    }
}

object Crypto {
    private val rnd = SecureRandom()
    private val p256: ECParameterSpec by lazy {
        AlgorithmParameters.getInstance("EC").apply { init(ECGenParameterSpec("secp256r1")) }
            .getParameterSpec(ECParameterSpec::class.java)
    }

    fun random(n: Int) = ByteArray(n).also { rnd.nextBytes(it) }

    fun sha256(b: ByteArray): ByteArray = MessageDigest.getInstance("SHA-256").digest(b)

    private fun hmac(key: ByteArray, data: ByteArray): ByteArray =
        Mac.getInstance("HmacSHA256").apply { init(SecretKeySpec(key, "HmacSHA256")) }.doFinal(data)

    /** HKDF-SHA256 (RFC 5869). */
    fun hkdf(ikm: ByteArray, salt: ByteArray, info: String, len: Int): ByteArray {
        val prk = hmac(if (salt.isEmpty()) ByteArray(32) else salt, ikm)
        val out = ByteArrayOutputStream()
        var t = ByteArray(0)
        var i = 1
        while (out.size() < len) {
            t = hmac(prk, t + info.toByteArray() + byteArrayOf(i.toByte()))
            out.write(t); i++
        }
        return out.toByteArray().copyOf(len)
    }

    fun newKeyPair(): KeyPair =
        KeyPairGenerator.getInstance("EC").apply { initialize(ECGenParameterSpec("secp256r1")) }.generateKeyPair()

    private fun fixed32(v: BigInteger): ByteArray {
        val b = v.toByteArray()
        return if (b.size >= 32) b.copyOfRange(b.size - 32, b.size) else ByteArray(32 - b.size) + b
    }

    /** X9.63 uncompressed point: 04 || X || Y, which is what CryptoKit's `x963Representation` is. */
    fun publicBytes(kp: KeyPair): ByteArray {
        val w = (kp.public as ECPublicKey).w
        return byteArrayOf(4) + fixed32(w.affineX) + fixed32(w.affineY)
    }

    /** Raw ECDH secret (the X coordinate) with the other side's X9.63 public key. */
    fun ecdh(mine: KeyPair, theirs: ByteArray): ByteArray {
        require(theirs.size == 65 && theirs[0].toInt() == 4) { "bad public key" }
        val point = ECPoint(BigInteger(1, theirs.copyOfRange(1, 33)), BigInteger(1, theirs.copyOfRange(33, 65)))
        val pub = KeyFactory.getInstance("EC").generatePublic(ECPublicKeySpec(point, p256))
        return KeyAgreement.getInstance("ECDH").apply { init(mine.private); doPhase(pub, true) }.generateSecret()
    }

    /** The six digits both screens show while pairing. */
    fun pairCode(shared: ByteArray, macPub: ByteArray, phonePub: ByteArray): String {
        val b = hkdf(shared, macPub + phonePub, "gooblink sas", 4)
        val n = (ByteBuffer.wrap(b).int.toLong() and 0xffffffffL) % 1_000_000
        return "%06d".format(n)
    }

    /** The key kept after pairing. */
    fun longTermKey(shared: ByteArray, macPub: ByteArray, phonePub: ByteArray): ByteArray =
        hkdf(shared, macPub + phonePub, "gooblink ltk", 32)

    /** Keys of one connection: (Mac → phone, phone → Mac). */
    fun sessionKeys(ltk: ByteArray, nonceMac: ByteArray, noncePhone: ByteArray): Pair<ByteArray, ByteArray> =
        hkdf(ltk, nonceMac + noncePhone, "gooblink m2p", 32) to hkdf(ltk, nonceMac + noncePhone, "gooblink p2m", 32)
}

/** One direction of a connection: AES-256-GCM, the nonce is the count of messages so far. */
class Sealer(key: ByteArray) {
    private val key = SecretKeySpec(key, "AES")
    private var n = 0L

    private fun cipher(mode: Int): Cipher {
        val nonce = ByteBuffer.allocate(12).putInt(0).putLong(n++).array()
        return Cipher.getInstance("AES/GCM/NoPadding").apply { init(mode, key, GCMParameterSpec(128, nonce)) }
    }

    fun seal(plain: ByteArray): ByteArray = cipher(Cipher.ENCRYPT_MODE).doFinal(plain)

    /** Throws when the message was not sealed with this key, or is out of order. */
    fun open(sealed: ByteArray): ByteArray = cipher(Cipher.DECRYPT_MODE).doFinal(sealed)
}
