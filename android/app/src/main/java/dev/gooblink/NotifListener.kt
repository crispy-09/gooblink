package dev.gooblink

import android.app.ActivityOptions
import android.app.Notification
import android.app.NotificationManager
import android.app.RemoteInput
import android.content.Intent
import android.os.Bundle
import android.service.notification.NotificationListenerService
import android.service.notification.StatusBarNotification
import android.util.Log
import org.json.JSONArray
import org.json.JSONObject

/**
 * Reads the phone's notifications for the Mac, and carries out what the Mac does with them
 * (dismiss, reply, press a button). Having this enabled is also what lets the app see media sessions
 * and switch Do Not Disturb.
 */
class NotifListener : NotificationListenerService() {
    /** What was sent for each notification key, to skip updates that change nothing. */
    private val sent = HashMap<String, Int>()
    private val calls = HashSet<String>()

    override fun onListenerConnected() {
        Bridge.listener = this
        Bridge.ensureLink()
        BridgeService.start(this)
        PhoneMedia.attach(this)
        sendAll()
        Bridge.sendStatus()
    }

    override fun onListenerDisconnected() {
        PhoneMedia.detach()
        if (Bridge.listener === this) Bridge.listener = null
        Bridge.sendStatus()
    }

    override fun onNotificationPosted(sbn: StatusBarNotification) { post(sbn, false) }

    override fun onNotificationRemoved(sbn: StatusBarNotification) {
        if (calls.remove(sbn.key) && calls.isEmpty()) Bridge.unmuteRinger()
        if (sent.remove(sbn.key) != null) Bridge.send(Bridge.msg("notif_rm").put("key", sbn.key))
    }

    override fun onInterruptionFilterChanged(interruptionFilter: Int) { Bridge.sendStatus() }

    /** Sends everything on the phone right now, then the list of keys so the Mac can drop what is gone. */
    fun sendAll() {
        if (!Bridge.ui.ready) return
        sent.clear()
        val active = try { activeNotifications } catch (e: Exception) { null } ?: return
        active.sortedBy { it.postTime }.forEach { post(it, true) }
        Bridge.send(Bridge.msg("notif_sync").put("keys", JSONArray(sent.keys)))
    }

    private fun wanted(sbn: StatusBarNotification, call: Boolean): Boolean {
        val n = sbn.notification
        if (!Bridge.store.sendNotifs) return false
        if (sbn.packageName == packageName) return false
        if (n.flags and Notification.FLAG_GROUP_SUMMARY != 0) return false
        if (sbn.packageName in Bridge.store.blocked) return false
        if (call) return true
        if (n.extras.containsKey(Notification.EXTRA_MEDIA_SESSION)) return false
        // Ongoing ones are mostly services saying they exist. Kept: those that show something moving (a
        // download, a timer, directions), which go over as one line that updates.
        if (sbn.isOngoing && !live(n)) return false
        val r = Ranking()
        if (currentRanking?.getRanking(sbn.key, r) == true) {
            val floor = if (Bridge.store.skipSilent) NotificationManager.IMPORTANCE_DEFAULT else NotificationManager.IMPORTANCE_LOW
            if (r.importance < floor) return false
        }
        return true
    }

    private fun live(n: Notification): Boolean {
        if (n.flags and Notification.FLAG_FOREGROUND_SERVICE != 0 && n.extras.getInt(Notification.EXTRA_PROGRESS_MAX) <= 0
            && !n.extras.getBoolean(Notification.EXTRA_SHOW_CHRONOMETER) && n.category != Notification.CATEGORY_NAVIGATION) return false
        return n.extras.getInt(Notification.EXTRA_PROGRESS_MAX) > 0 || n.extras.getBoolean(Notification.EXTRA_SHOW_CHRONOMETER) ||
            n.category in setOf(Notification.CATEGORY_NAVIGATION, Notification.CATEGORY_PROGRESS, Notification.CATEGORY_STOPWATCH, Notification.CATEGORY_WORKOUT)
    }
    /** When each updating notification was last sent: some change every second, which is more than the link needs. */
    private val liveSent = HashMap<String, Long>()

    private fun post(sbn: StatusBarNotification, old: Boolean) {
        if (!Bridge.ui.ready) return
        val n = sbn.notification
        val call = n.category == Notification.CATEGORY_CALL
        if (!wanted(sbn, call)) return
        val x = n.extras
        var title = x.getCharSequence(Notification.EXTRA_TITLE)?.toString().orEmpty()
        var text = (x.getCharSequence(Notification.EXTRA_BIG_TEXT) ?: x.getCharSequence(Notification.EXTRA_TEXT))?.toString().orEmpty()
        // A conversation: show the newest message, and who said it when it is a group.
        val messages = x.getParcelableArray(Notification.EXTRA_MESSAGES, Bundle::class.java)
        messages?.lastOrNull()?.let { m ->
            val body = m.getCharSequence("text")?.toString()
            val sender = m.getCharSequence("sender")?.toString()
            val conv = x.getCharSequence(Notification.EXTRA_CONVERSATION_TITLE)?.toString()
            if (!body.isNullOrEmpty()) {
                text = if (x.getBoolean(Notification.EXTRA_IS_GROUP_CONVERSATION) && !sender.isNullOrEmpty() && sender != title) "$sender: $body" else body
                if (!conv.isNullOrEmpty()) title = conv
            }
        }
        if (title.isBlank() && text.isBlank()) return
        title = title.take(200); text = text.take(1500)
        val sub = x.getCharSequence(Notification.EXTRA_SUB_TEXT)?.toString().orEmpty().take(100)

        val actions = JSONArray()
        var reply = -1
        n.actions?.forEachIndexed { i, a ->
            if (a.remoteInputs?.any { it.allowFreeFormInput } == true) { if (reply < 0) reply = i }
            else if (a.remoteInputs.isNullOrEmpty() && actions.length() < 3 && !a.title.isNullOrBlank())
                actions.put(JSONObject().put("i", i).put("title", a.title.toString().take(40)))
        }

        val isLive = sbn.isOngoing && !call
        val max = x.getInt(Notification.EXTRA_PROGRESS_MAX)
        val progress = if (isLive && max > 0 && !x.getBoolean(Notification.EXTRA_PROGRESS_INDETERMINATE)) (100L * x.getInt(Notification.EXTRA_PROGRESS) / max).toInt().coerceIn(0, 100) else -1
        val hash = listOf(title, text, sub, actions.toString(), reply, progress).hashCode()
        if (sent[sbn.key] == hash) return
        if (isLive) {
            val now = android.os.SystemClock.elapsedRealtime()
            if (now - (liveSent[sbn.key] ?: 0L) < 3000) return
            liveSent[sbn.key] = now
            if (liveSent.size > 60) liveSent.clear()
        }
        sent[sbn.key] = hash
        if (call) calls.add(sbn.key)
        Bridge.send(Bridge.msg("notif")
            .put("key", sbn.key).put("pkg", sbn.packageName).put("app", Bridge.appLabel(sbn.packageName))
            .put("title", title).put("text", text).put("sub", sub)
            .put("time", sbn.postTime).put("h", hash)
            .put("call", call).put("old", old).put("live", isLive).put("progress", progress)
            .put("reply", reply).put("actions", actions))
    }

    private fun find(key: String): StatusBarNotification? =
        try { getActiveNotifications(arrayOf(key))?.firstOrNull() } catch (e: Exception) { null }

    fun dismiss(key: String) {
        try { cancelNotification(key) } catch (e: Exception) { Log.w(TAG, "dismiss: $e") }
    }

    private fun options(): Bundle =
        ActivityOptions.makeBasic()
            .setPendingIntentBackgroundActivityStartMode(ActivityOptions.MODE_BACKGROUND_ACTIVITY_START_ALLOWED)
            .toBundle()

    fun reply(key: String, text: String) {
        val a = find(key)?.notification?.actions?.firstOrNull { ac -> ac.remoteInputs?.any { it.allowFreeFormInput } == true } ?: return
        val inputs = a.remoteInputs ?: return
        val results = Bundle()
        inputs.filter { it.allowFreeFormInput }.forEach { results.putCharSequence(it.resultKey, text) }
        val intent = Intent()
        RemoteInput.addResultsToIntent(inputs, intent, results)
        try { a.actionIntent.send(this, 0, intent, null, null, null, options()) } catch (e: Exception) { Log.w(TAG, "reply: $e") }
    }

    /** Opens what the notification leads to, as a tap on it would. */
    fun open(key: String) {
        val intent = find(key)?.notification?.contentIntent ?: return
        try { intent.send(this, 0, null, null, null, null, options()) } catch (e: Exception) { Log.w(TAG, "open: $e") }
    }

    /**
     * No sound or vibration for notifications while someone is at the Mac, which shows them anyway. Calls still
     * ring. The hint lasts only as long as this listener, and is taken back when the Mac goes.
     */
    fun quiet(on: Boolean) {
        try { requestListenerHints(if (on) HINT_HOST_DISABLE_NOTIFICATION_EFFECTS else 0) } catch (e: Exception) { Log.w(TAG, "quiet: $e") }
    }

    fun act(key: String, index: Int) {
        val a = find(key)?.notification?.actions?.getOrNull(index) ?: return
        try { a.actionIntent.send(this, 0, null, null, null, null, options()) } catch (e: Exception) { Log.w(TAG, "action: $e") }
    }

    private companion object { const val TAG = "GoobLink" }
}
