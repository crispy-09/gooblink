package dev.gooblink

import android.annotation.SuppressLint
import android.bluetooth.BluetoothDevice
import android.bluetooth.BluetoothGatt
import android.bluetooth.BluetoothGattCharacteristic
import android.bluetooth.BluetoothGattDescriptor
import android.bluetooth.BluetoothGattServer
import android.bluetooth.BluetoothGattServerCallback
import android.bluetooth.BluetoothGattService
import android.bluetooth.BluetoothManager
import android.bluetooth.BluetoothProfile
import android.bluetooth.BluetoothStatusCodes
import android.bluetooth.le.AdvertiseCallback
import android.bluetooth.le.AdvertiseData
import android.bluetooth.le.AdvertiseSettings
import android.content.Context
import android.os.Handler
import android.os.ParcelUuid
import android.util.Log

/**
 * The phone's end of the BLE link: it advertises one service and the Mac connects to it.
 * The Mac writes frames to RX; the phone sends frames as notifications on TX.
 *
 * All callbacks are delivered on [h]; all methods must be called on it.
 */
@SuppressLint("MissingPermission")
class BleLink(private val ctx: Context, private val h: Handler, private val cb: Callback) {
    interface Callback {
        /** The Mac is connected and listening. */
        fun onLinkUp()
        fun onLinkDown()
        fun onFrame(type: Int, body: ByteArray)
        /** True while a Mac that proved it has the key is connected: no other device may take over. */
        fun linkIsTrusted(): Boolean
    }

    private val mgr = ctx.getSystemService(BluetoothManager::class.java)
    private var server: BluetoothGattServer? = null
    private var tx: BluetoothGattCharacteristic? = null
    private var advertising = false

    private var dev: BluetoothDevice? = null

    /**
     * How often the two radios talk is the Mac's choice, and left alone it settles on a slow rhythm that holds a
     * file transfer to a few tens of kilobytes a second. A device may ask for a faster one, but Android only lets
     * the side that opened a GATT *client* connection ask: so, for the length of a transfer, this phone opens one
     * back to the Mac on the link that is already there and asks for the fastest rhythm. The Mac may say no.
     */
    private var speedUp: android.bluetooth.BluetoothGatt? = null

    @android.annotation.SuppressLint("MissingPermission")
    fun fast(on: Boolean) = h.post {
        val d = dev ?: return@post
        if (!on) {
            speedUp?.let { g ->
                try { g.requestConnectionPriority(android.bluetooth.BluetoothGatt.CONNECTION_PRIORITY_BALANCED) } catch (_: Exception) {}
                // Closed, not disconnected: the link itself stays, held by this app's GATT server.
                h.postDelayed({ try { g.close() } catch (_: Exception) {} }, 1500)
            }
            speedUp = null
            return@post
        }
        if (speedUp != null) return@post
        try {
            speedUp = d.connectGatt(ctx, false, object : android.bluetooth.BluetoothGattCallback() {
                override fun onConnectionStateChange(g: android.bluetooth.BluetoothGatt, status: Int, newState: Int) {
                    if (newState == android.bluetooth.BluetoothProfile.STATE_CONNECTED) {
                        val ok = try { g.requestConnectionPriority(android.bluetooth.BluetoothGatt.CONNECTION_PRIORITY_HIGH) } catch (e: Exception) { false }
                        Log.d(TAG, "asked the Mac for a faster rhythm: $ok")
                    }
                }
            }, BluetoothDevice.TRANSPORT_LE)
        } catch (e: Exception) { Log.w(TAG, "speed-up: $e") }
    }
    private var mtu = 23
    private val framer = Framer()
    private val queue = ArrayDeque<ByteArray>()
    private var queued = 0
    private var offset = 0
    private var inFlight = false
    private val stuck = Runnable { Log.w(TAG, "notification never confirmed"); drop() }

    val running get() = server != null
    val connected get() = dev != null

    fun start(): Boolean {
        if (server != null) return true
        val adapter = mgr?.adapter ?: return false
        if (!adapter.isEnabled) return false
        val s = try { mgr.openGattServer(ctx, gattCb) } catch (e: SecurityException) { null } ?: return false
        val service = BluetoothGattService(Proto.SERVICE, BluetoothGattService.SERVICE_TYPE_PRIMARY)
        service.addCharacteristic(BluetoothGattCharacteristic(
            Proto.RX,
            BluetoothGattCharacteristic.PROPERTY_WRITE or BluetoothGattCharacteristic.PROPERTY_WRITE_NO_RESPONSE,
            BluetoothGattCharacteristic.PERMISSION_WRITE))
        val t = BluetoothGattCharacteristic(Proto.TX, BluetoothGattCharacteristic.PROPERTY_NOTIFY, 0)
        t.addDescriptor(BluetoothGattDescriptor(Proto.CCCD,
            BluetoothGattDescriptor.PERMISSION_READ or BluetoothGattDescriptor.PERMISSION_WRITE))
        service.addCharacteristic(t)
        tx = t
        server = s
        if (!s.addService(service)) { stop(); return false }
        return true
    }

    fun stop() {
        h.removeCallbacks(stuck)
        if (advertising) {
            try { mgr?.adapter?.bluetoothLeAdvertiser?.stopAdvertising(advCb) } catch (_: Exception) {}
            advertising = false
        }
        val had = dev != null
        try { server?.close() } catch (_: Exception) {}
        server = null; tx = null
        clear()
        if (had) cb.onLinkDown()
    }

    private fun advertise() {
        if (advertising) return
        val adv = mgr?.adapter?.bluetoothLeAdvertiser ?: return
        val settings = AdvertiseSettings.Builder()
            .setAdvertiseMode(AdvertiseSettings.ADVERTISE_MODE_BALANCED)
            .setTxPowerLevel(AdvertiseSettings.ADVERTISE_TX_POWER_MEDIUM)
            .setConnectable(true)
            .setTimeout(0)
            .build()
        // Only the service id: a 128-bit id leaves no room for the name in the 31 bytes.
        val data = AdvertiseData.Builder().setIncludeDeviceName(false).addServiceUuid(ParcelUuid(Proto.SERVICE)).build()
        try { adv.startAdvertising(settings, data, advCb); advertising = true } catch (e: Exception) { Log.w(TAG, "advertise: $e") }
    }

    private val advCb = object : AdvertiseCallback() {
        override fun onStartFailure(errorCode: Int) {
            h.post {
                if (errorCode != ADVERTISE_FAILED_ALREADY_STARTED) {
                    advertising = false
                    Log.w(TAG, "advertising failed: $errorCode")
                    h.postDelayed({ if (server != null) advertise() }, 5000)
                }
            }
        }
    }

    /** Queues one frame for the Mac. Dropped when no Mac is listening. */
    fun send(frame: ByteArray) {
        if (dev == null) return
        if (queued + frame.size > MAX_QUEUE) { Log.w(TAG, "send queue full"); drop(); return }
        queue.addLast(frame); queued += frame.size
        pump()
    }

    /** Ends the connection (as far as a peripheral can: the Mac is told to go away by silence). */
    fun drop() {
        val d = dev ?: return
        clear()
        try { server?.cancelConnection(d) } catch (_: Exception) {}
        cb.onLinkDown()
    }

    private fun clear() {
        dev = null; mtu = 23; inFlight = false; offset = 0
        queue.clear(); queued = 0; framer.reset()
        h.removeCallbacks(stuck)
    }

    private fun pump() {
        val d = dev ?: return
        val s = server ?: return
        val c = tx ?: return
        if (inFlight) return
        val head = queue.firstOrNull() ?: return
        // An attribute value is at most 512 bytes, even when the packet has room for 514.
        val n = minOf(mtu - 3, 512, head.size - offset)
        val piece = head.copyOfRange(offset, offset + n)
        val r = try { s.notifyCharacteristicChanged(d, c, false, piece) } catch (e: Exception) { Log.w(TAG, "notify: $e"); -1 }
        when (r) {
            BluetoothStatusCodes.SUCCESS -> {
                inFlight = true
                offset += n
                if (offset >= head.size) { queue.removeFirst(); queued -= head.size; offset = 0 }
                h.postDelayed(stuck, 10_000)
            }
            BluetoothStatusCodes.ERROR_GATT_WRITE_REQUEST_BUSY -> h.postDelayed({ pump() }, 20)
            else -> { Log.w(TAG, "notify failed: $r"); drop() }
        }
    }

    private val gattCb = object : BluetoothGattServerCallback() {
        override fun onServiceAdded(status: Int, service: BluetoothGattService?) {
            h.post { if (status == BluetoothGatt.GATT_SUCCESS) advertise() else Log.w(TAG, "addService: $status") }
        }

        override fun onConnectionStateChange(device: BluetoothDevice, status: Int, newState: Int) {
            h.post {
                if (newState == BluetoothProfile.STATE_CONNECTED) {
                    if (dev == null) mtu = 23          // the size agreed with the last device no longer holds
                    // Without this some phones drop the central again a few seconds later.
                    try { server?.connect(device, false) } catch (_: Exception) {}
                } else if (newState == BluetoothProfile.STATE_DISCONNECTED) {
                    if (device == dev) { clear(); cb.onLinkDown() }
                    advertise()
                }
            }
        }

        override fun onMtuChanged(device: BluetoothDevice, m: Int) {
            h.post { if (device == dev || dev == null) mtu = m.coerceIn(23, 517) }
        }

        override fun onDescriptorReadRequest(device: BluetoothDevice, requestId: Int, offset: Int, descriptor: BluetoothGattDescriptor) {
            h.post {
                val v = if (device == dev) BluetoothGattDescriptor.ENABLE_NOTIFICATION_VALUE else BluetoothGattDescriptor.DISABLE_NOTIFICATION_VALUE
                try { server?.sendResponse(device, requestId, BluetoothGatt.GATT_SUCCESS, 0, v) } catch (_: Exception) {}
            }
        }

        override fun onDescriptorWriteRequest(
            device: BluetoothDevice, requestId: Int, descriptor: BluetoothGattDescriptor,
            preparedWrite: Boolean, responseNeeded: Boolean, offset: Int, value: ByteArray?,
        ) {
            h.post {
                val on = value != null && value.contentEquals(BluetoothGattDescriptor.ENABLE_NOTIFICATION_VALUE)
                var ok = descriptor.uuid == Proto.CCCD
                if (ok && on && device != dev) {
                    // A second device may only take over while the first has not proved itself.
                    if (dev != null && cb.linkIsTrusted()) ok = false
                    else {
                        val keepMtu = if (dev == null) mtu else 23
                        if (dev != null) { clear(); cb.onLinkDown() }
                        dev = device; mtu = keepMtu
                        cb.onLinkUp()
                    }
                } else if (ok && !on && device == dev) {
                    clear(); cb.onLinkDown()
                }
                if (responseNeeded) {
                    val st = if (ok) BluetoothGatt.GATT_SUCCESS else BluetoothGatt.GATT_WRITE_NOT_PERMITTED
                    try { server?.sendResponse(device, requestId, st, 0, null) } catch (_: Exception) {}
                }
            }
        }

        override fun onCharacteristicWriteRequest(
            device: BluetoothDevice, requestId: Int, characteristic: BluetoothGattCharacteristic,
            preparedWrite: Boolean, responseNeeded: Boolean, offset: Int, value: ByteArray?,
        ) {
            h.post {
                val ok = device == dev && characteristic.uuid == Proto.RX && !preparedWrite && value != null
                if (!ok) Log.d(TAG, "write refused (${value?.size} bytes, prepared=$preparedWrite)")
                if (responseNeeded) {
                    val st = if (ok) BluetoothGatt.GATT_SUCCESS else BluetoothGatt.GATT_WRITE_NOT_PERMITTED
                    try { server?.sendResponse(device, requestId, st, 0, null) } catch (_: Exception) {}
                }
                if (!ok) return@post
                val frames = try { framer.feed(value!!) } catch (e: Exception) { Log.w(TAG, "$e"); drop(); return@post }
                for ((type, body) in frames) {
                    if (device != dev) break          // a frame handler ended the connection
                    cb.onFrame(type, body)
                }
            }
        }

        override fun onExecuteWrite(device: BluetoothDevice, requestId: Int, execute: Boolean) {
            h.post { try { server?.sendResponse(device, requestId, BluetoothGatt.GATT_SUCCESS, 0, null) } catch (_: Exception) {} }
        }

        override fun onNotificationSent(device: BluetoothDevice, status: Int) {
            h.post {
                if (device != dev) return@post
                h.removeCallbacks(stuck)
                inFlight = false
                if (status != BluetoothGatt.GATT_SUCCESS) { Log.w(TAG, "notification not sent: $status"); drop() } else pump()
            }
        }
    }

    private companion object {
        const val TAG = "GoobLink"
        const val MAX_QUEUE = 2 shl 20
    }
}
