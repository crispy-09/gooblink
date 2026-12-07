package dev.gooblink

import android.app.Notification
import android.app.NotificationManager
import android.content.BroadcastReceiver
import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.media.AudioManager
import android.media.MediaMetadata
import android.media.session.MediaController
import android.media.session.MediaSession
import android.media.session.MediaSessionManager
import android.media.session.PlaybackState
import android.os.SystemClock
import android.util.Base64
import android.util.Log
import android.view.KeyEvent
import org.json.JSONArray
import org.json.JSONObject
import java.io.ByteArrayOutputStream
import java.security.MessageDigest
import kotlin.math.abs

/** What is playing on the phone, for the Mac, and the Mac's remote control of it. */
object PhoneMedia {
    const val SYMFONIUM = "app.symfonik.music.player"
    private var msm: MediaSessionManager? = null
    private var comp: ComponentName? = null
    private var all: List<MediaController> = emptyList()
    private var current: MediaController? = null
    private var volumeReceiver: BroadcastReceiver? = null

    private var lastKey = ""
    private var lastPos = 0L
    private var lastAt = 0L
    private var lastRate = 0f
    private var artKey = ""
    private var artHash = ""
    private var artBytes: ByteArray? = null

    private val push = Runnable { pushNow() }
    private val sessionsChanged = MediaSessionManager.OnActiveSessionsChangedListener { adopt(it ?: emptyList()) }
    private val cb = object : MediaController.Callback() {
        override fun onPlaybackStateChanged(state: PlaybackState?) = changed()
        override fun onMetadataChanged(metadata: MediaMetadata?) = changed()
        override fun onSessionDestroyed() = refresh()
    }

    fun attach(l: NotifListener) {
        detach()
        unmuteLeftover()
        val m = l.getSystemService(MediaSessionManager::class.java)
        val c = ComponentName(l, NotifListener::class.java)
        msm = m; comp = c
        try {
            m.addOnActiveSessionsChangedListener(sessionsChanged, c, Bridge.h)
            adopt(m.getActiveSessions(c))
        } catch (e: SecurityException) { msm = null }
        volumeReceiver = object : BroadcastReceiver() {
            override fun onReceive(ctx: Context?, i: Intent?) = changed()
        }.also { Bridge.app.registerReceiver(it, IntentFilter("android.media.VOLUME_CHANGED_ACTION"), Context.RECEIVER_EXPORTED) }
    }

    fun detach() {
        try { msm?.removeOnActiveSessionsChangedListener(sessionsChanged) } catch (_: Exception) {}
        all.forEach { try { it.unregisterCallback(cb) } catch (_: Exception) {} }
        all = emptyList(); current = null; msm = null
        volumeReceiver?.let { try { Bridge.app.unregisterReceiver(it) } catch (_: Exception) {} }
        volumeReceiver = null
    }

    private fun refresh() {
        val m = msm ?: return
        try { adopt(m.getActiveSessions(comp)) } catch (_: Exception) {}
    }

    private fun adopt(list: List<MediaController>) {
        all.forEach { try { it.unregisterCallback(cb) } catch (_: Exception) {} }
        // Our own session is the Mac's music shown on the phone: sending it back would loop.
        all = list.filter { it.packageName != Bridge.app.packageName }
        all.forEach { it.registerCallback(cb, Bridge.h) }
        changed()
    }

    private fun changed() {
        // Between two songs of a list every moment counts (the music is muted until the right one shows).
        if (asking != null) tendFeed()
        Bridge.h.removeCallbacks(push)
        Bridge.h.postDelayed(push, 150)
    }

    /** Sends the current state again even if nothing changed (new session). */
    fun resend() { lastKey = ""; changed() }

    private fun volume(): Double {
        val am = Bridge.app.getSystemService(AudioManager::class.java)
        val max = am.getStreamMaxVolume(AudioManager.STREAM_MUSIC)
        return if (max <= 0) 0.0 else am.getStreamVolume(AudioManager.STREAM_MUSIC).toDouble() / max
    }

    /**
     * A song asked for with the Mac out of reach (its music carried on here while it sleeps) has started: go to
     * where the Mac was and line up what it had next. With the link up this is done further down, where the Mac
     * is told as well.
     */
    private fun settleWithoutMac() {
        val (want, pos, until) = pendingSeek ?: return
        val now = SystemClock.elapsedRealtime()
        if (now > until) { pendingSeek = null; pendingQueue = emptyList(); return }
        val c = all.firstOrNull {
            it.playbackState?.state == PlaybackState.STATE_PLAYING && same(it.metadata?.getString(MediaMetadata.METADATA_KEY_TITLE).orEmpty(), want)
        } ?: return
        Bridge.h.removeCallbacks(searchInstead)
        pendingSeek = null
        val dur = c.metadata?.getLong(MediaMetadata.METADATA_KEY_DURATION) ?: 0L
        // The Mac was asleep meanwhile: from where it stopped, not later.
        if (pos > 3000 && (dur <= 0 || pos < dur - 2000)) c.transportControls.seekTo(pos)
        if (c.packageName == SYMFONIUM) queueInSymfonium() else startFeeding(c.packageName, c.metadata?.getString(MediaMetadata.METADATA_KEY_TITLE).orEmpty())
    }

    /**
     * Where YouTube on this phone is in its video (ms), pausing it: for a video shared to the Mac, so it opens
     * there at the same point. Null when YouTube isn't playing or holding one.
     */
    fun leaveYouTube(): Long? {
        val c = all.firstOrNull { it.packageName.contains("youtube") && !it.packageName.contains("music") } ?: return null
        val st = c.playbackState ?: return null
        var pos = st.position
        if (st.state == PlaybackState.STATE_PLAYING) {
            pos += ((SystemClock.elapsedRealtime() - st.lastPositionUpdateTime) * st.playbackSpeed).toLong()
            c.transportControls.pause()
        } else if (st.state != PlaybackState.STATE_PAUSED) return null
        return pos.takeIf { it > 0 }
    }

    private fun pushNow() {
        tendFeed()
        if (!Bridge.ui.ready) { settleWithoutMac(); return }
        if (!Bridge.store.sendMedia) {
            if (lastKey != "off") { lastKey = "off"; Bridge.send(Bridge.msg("media").put("title", "")) }
            return
        }
        val usable = all.filter { !it.metadata?.getString(MediaMetadata.METADATA_KEY_TITLE).isNullOrEmpty() || it.playbackState?.state == PlaybackState.STATE_PLAYING }
        val chosen = Bridge.store.mediaPkg
        val c = usable.firstOrNull { it.packageName == chosen }
            ?: usable.firstOrNull { it.playbackState?.state == PlaybackState.STATE_PLAYING }
            ?: current?.takeIf { it in usable } ?: usable.firstOrNull()
        current = c
        // Every player with something loaded, so the Mac can offer a choice.
        val sessions = JSONArray()
        usable.distinctBy { it.packageName }.forEach {
            sessions.put(JSONObject().put("pkg", it.packageName).put("app", Bridge.appLabel(it.packageName))
                .put("playing", it.playbackState?.state == PlaybackState.STATE_PLAYING))
        }
        val md = c?.metadata
        val st = c?.playbackState
        val title = (md?.getString(MediaMetadata.METADATA_KEY_TITLE) ?: md?.getString(MediaMetadata.METADATA_KEY_DISPLAY_TITLE)).orEmpty()
        if (c == null || title.isEmpty()) {
            if (lastKey != "none") { lastKey = "none"; Bridge.send(Bridge.msg("media").put("title", "").put("vol", volume())) }
            return
        }
        val artist = (md?.getString(MediaMetadata.METADATA_KEY_ARTIST) ?: md?.getString(MediaMetadata.METADATA_KEY_ALBUM_ARTIST)
            ?: md?.getString(MediaMetadata.METADATA_KEY_DISPLAY_SUBTITLE)).orEmpty()
        val album = md?.getString(MediaMetadata.METADATA_KEY_ALBUM).orEmpty()
        val dur = md?.getLong(MediaMetadata.METADATA_KEY_DURATION)?.coerceAtLeast(0) ?: 0
        val playing = st?.state == PlaybackState.STATE_PLAYING
        val rate = if (playing) (st?.playbackSpeed ?: 1f).let { if (it <= 0f) 1f else it } else 0f
        val now = SystemClock.elapsedRealtime()
        var pos = st?.position?.coerceAtLeast(0) ?: 0
        if (playing && st != null && st.lastPositionUpdateTime > 0) pos += ((now - st.lastPositionUpdateTime) * rate).toLong()
        if (dur > 0) pos = pos.coerceAtMost(dur)

        val bmp = md?.getBitmap(MediaMetadata.METADATA_KEY_ALBUM_ART) ?: md?.getBitmap(MediaMetadata.METADATA_KEY_ART)
            ?: md?.getBitmap(MediaMetadata.METADATA_KEY_DISPLAY_ICON)
        val ak = if (bmp == null) "" else "$title|$artist|$album|${bmp.width}x${bmp.height}|${bmp.generationId}"
        if (ak != artKey) {
            artKey = ak
            artBytes = bmp?.let { jpeg(it) }
            artHash = artBytes?.let { md5(it) }.orEmpty()
        }

        val vol = volume()
        val canSearch = ((st?.actions ?: 0) and PlaybackState.ACTION_PLAY_FROM_SEARCH) != 0L
        val key = listOf(c.packageName, title, artist, album, dur, playing, artHash, (vol * 100).toInt(), sessions, chosen).joinToString("|")
        // A song asked for by the Mac has started: go to where the Mac was.
        pendingSeek?.let { (want, pos, until) ->
            if (now > until) { Log.i("GoobLink", "playsearch: gave up waiting, ${pendingQueue.size} dropped"); pendingSeek = null; pendingQueue = emptyList() }
            else if (same(title, want)) {
                // It is loading or playing: no need to ask a second way.
                Bridge.h.removeCallbacks(searchInstead)
                if (playing) {
                    pendingSeek = null
                    // The Mac played on while the song was looked up here.
                    val at = pos + if (pendingMoving) now - (until - SEEK_WAIT_MS) else 0
                    if (at > 3000 && (dur <= 0 || at < dur - 2000)) c.transportControls.seekTo(at)
                    if (c.packageName == SYMFONIUM) queueInSymfonium() else startFeeding(c.packageName, title)
                    // No return: the Mac pauses when it hears that this song plays here.
                }
            }
        }
        val expected = lastPos + ((now - lastAt) * lastRate).toLong()
        if (key == lastKey && abs(pos - expected) < 1500) return
        lastKey = key; lastPos = pos; lastAt = now; lastRate = rate
        Bridge.send(Bridge.msg("media")
            .put("pkg", c.packageName).put("app", Bridge.appLabel(c.packageName))
            .put("title", title).put("artist", artist).put("album", album)
            .put("dur", dur).put("pos", pos).put("playing", playing).put("rate", rate.toDouble())
            .put("vol", vol).put("art", artHash)
            .put("sessions", sessions).put("sel", chosen).put("search", canSearch).put("queue", c.packageName == SYMFONIUM))
    }

    fun sendArt(hash: String) {
        val b = artBytes ?: return
        if (hash != artHash) return
        Bridge.send(Bridge.msg("art").put("hash", hash).put("d", Base64.encodeToString(b, Base64.NO_WRAP)))
    }

    fun command(m: JSONObject) {
        val am = Bridge.app.getSystemService(AudioManager::class.java)
        val cmd = m.optString("cmd")
        if (cmd == "vol") {
            val max = am.getStreamMaxVolume(AudioManager.STREAM_MUSIC)
            am.setStreamVolume(AudioManager.STREAM_MUSIC, Math.round(m.optDouble("v", 0.0).coerceIn(0.0, 1.0) * max).toInt(), 0)
            return
        }
        if (cmd == "select") {
            Bridge.store.mediaPkg = m.optString("pkg")
            resend()
            return
        }
        if (cmd == "playsearch") {
            // Carry on here with what the Mac was playing: the player looks the song up in its own library.
            val pkg = m.optString("pkg")
            val target = all.firstOrNull { it.packageName == pkg } ?: current ?: return
            val title = m.optString("title"); val artist = m.optString("artist"); val album = m.optString("album")
            pendingSeek = Triple(title, m.optLong("pos"), SystemClock.elapsedRealtime() + SEEK_WAIT_MS)
            pendingMoving = m.optBoolean("playing", true)
            Bridge.h.removeCallbacks(searchInstead)
            Bridge.h.removeCallbacksAndMessages(QUEUE_TOKEN)
            symQueuing = false; symNextAt = 0L
            stopFeeding()
            val q = m.optJSONArray("queue")
            pendingQueue = (0 until (q?.length() ?: 0)).mapNotNull { q?.optJSONObject(it) }
            Log.i("GoobLink", "playsearch: ${pendingQueue.size} songs up next, to ${if (target.packageName == SYMFONIUM) "symfonium" else "other"}")
            val bySearch = Runnable {
                search(target, title, artist, album)
            }
            given = mutableListOf(JSONObject().put("t", title).put("a", artist).put("al", album)); givenAt = 0
            if (target.packageName == SYMFONIUM) {
                // Symfonium takes requests from other apps, one song each: this one now, the Mac's queue once it plays.
                symfonium(title, artist, album, append = false)
                // Should it not start, ask the ordinary way.
                searchInstead = bySearch
                Bridge.h.postDelayed(bySearch, 6000)
            } else bySearch.run()
            return
        }
        // Next, pressed on the Mac while this app keeps the list: the list's next song, not the player's.
        if (cmd == "next" && fed.isNotEmpty() && current?.packageName == fedPkg) { feed(); return }
        val t = current?.transportControls
        if (t == null) {
            // Nothing has a session yet: a media key lets the last player start again.
            val code = when (cmd) {
                "play", "toggle" -> KeyEvent.KEYCODE_MEDIA_PLAY
                "pause" -> KeyEvent.KEYCODE_MEDIA_PAUSE
                "next" -> KeyEvent.KEYCODE_MEDIA_NEXT
                "prev" -> KeyEvent.KEYCODE_MEDIA_PREVIOUS
                else -> return
            }
            am.dispatchMediaKeyEvent(KeyEvent(KeyEvent.ACTION_DOWN, code))
            am.dispatchMediaKeyEvent(KeyEvent(KeyEvent.ACTION_UP, code))
            return
        }
        when (cmd) {
            "play" -> t.play()
            "pause" -> t.pause()
            "toggle" -> if (current?.playbackState?.state == PlaybackState.STATE_PLAYING) t.pause() else t.play()
            "next" -> t.skipToNext()
            "prev" -> t.skipToPrevious()
            "seek" -> t.seekTo(m.optLong("pos"))
        }
    }

    /** (title wanted, the Mac's position when it asked, give up after). */
    private var pendingSeek: Triple<String, Long, Long>? = null
    private const val SEEK_WAIT_MS = 15_000L
    /** The Mac was playing (not paused) when it asked, so its position has moved on since. */
    private var pendingMoving = true
    /** The Mac's upcoming songs, waiting for the first one to start. */
    private var pendingQueue: List<JSONObject> = emptyList()
    private var searchInstead = Runnable { }
    private val QUEUE_TOKEN = Any()
    /** Songs are being added to Symfonium for the last hand-over, the next one no earlier than symNextAt (uptime). */
    private var symQueuing = false
    private var symNextAt = 0L
    /**
     * What the last hand-over asked the player for: the song, then the songs up next added after it. Symfonium
     * shows other apps its queue only as of its last song change, so songs added since are missing from what it
     * shows; this fills them in.
     */
    private var given: MutableList<JSONObject> = mutableListOf()
    private var givenAt = 0

    /** Symfonium's documented broadcast API (docs.symfonium.app, "Symfonium API"): start a song, or add one to the end of its queue. */
    private fun symfonium(title: String, artist: String, album: String, append: Boolean) {
        val i = Intent("app.symfonium.api.MEDIA_START")
            .setComponent(ComponentName(SYMFONIUM, "app.symfonium.remote.api.ApiReceiver"))
            .putExtra("MEDIA_TYPE", "song").putExtra("NAME", title)
        if (artist.isNotEmpty()) i.putExtra("ARTIST", artist)
        if (album.isNotEmpty()) i.putExtra("ALBUM", album)
        if (append) i.putExtra("QUEUE", 2)
        try { Bridge.app.sendBroadcast(i) } catch (_: Exception) {}
    }

    /** Requests sent in a burst get lost (reported by its users), so they go out one at a time. */
    private fun queueInSymfonium() {
        val q = pendingQueue
        pendingQueue = emptyList()
        symQueuing = true
        addToSymfonium(q)
    }

    /** Adds songs to the end of Symfonium's queue, one every 160 ms after those already on their way. */
    private fun addToSymfonium(q: List<JSONObject>) {
        if (q.isEmpty()) return
        val now = SystemClock.uptimeMillis()
        var at = maxOf(now + 400, symNextAt)
        q.forEachIndexed { n, e ->
            Bridge.h.postAtTime({
                symfonium(e.optString("t"), e.optString("a"), e.optString("al"), append = true)
                if (n == q.size - 1) Log.i("GoobLink", "symfonium: ${q.size} songs added")
            }, QUEUE_TOKEN, at)
            at += 160L
        }
        symNextAt = at
        given.addAll(q)
    }

    /**
     * The rest of the computer's queue, sent after the song so as not to hold it back (`mqueue`): added in line,
     * wherever the hand-over has got to.
     */
    fun moreQueue(m: JSONObject) {
        val q = m.optJSONArray("queue") ?: return
        val more = (0 until q.length()).mapNotNull { q.optJSONObject(it) }
        Log.i("GoobLink", "mqueue: ${more.size} more songs up next")
        when {
            pendingSeek != null -> pendingQueue = pendingQueue + more
            symQueuing && current?.packageName == SYMFONIUM -> addToSymfonium(more)
            fedPkg.isNotEmpty() -> { fed.addAll(more); note() }
        }
    }

    private fun search(c: MediaController, title: String, artist: String, album: String) {
        val extras = android.os.Bundle().apply {
            putString(android.provider.MediaStore.EXTRA_MEDIA_FOCUS, android.provider.MediaStore.Audio.Media.ENTRY_CONTENT_TYPE)
            putString(android.provider.MediaStore.EXTRA_MEDIA_TITLE, title)
            putString(android.provider.MediaStore.EXTRA_MEDIA_ARTIST, artist)
            putString(android.provider.MediaStore.EXTRA_MEDIA_ALBUM, album)
        }
        c.transportControls.playFromSearch(listOf(title, artist).filter { it.isNotEmpty() }.joinToString(" "), extras)
    }

    // A player that takes no queue from other apps (anything but Symfonium) gets the Mac's upcoming songs one at a
    // time: this app keeps the list and asks for the next song by name just as the current one ends.

    private var fed: MutableList<JSONObject> = mutableListOf()
    private var fedPkg = ""
    /** The song from the list that is playing, and where it was when last looked at. */
    private var fedTitle = ""
    private var fedPos = 0L
    private var fedDur = 0L
    private var fedAt = 0L
    private var fedRate = 0f
    /** A song that was asked for and hasn't started yet: (title, give up at). */
    private var asking: Pair<String, Long>? = null
    private var askedItem: JSONObject? = null
    private var askedAt = 0L
    /** Asked ahead of the current song's end, so how long it took says how quick this player is. */
    private var timedAsk = false
    /** The song given up on last: it may still turn up, late. */
    private var missed = ""
    private var misses = 0
    private val feedNext = Runnable {
        val now = SystemClock.elapsedRealtime()
        val left = if (fedRate > 0f) ((fedDur - fedPos - (now - fedAt) * fedRate) / fedRate).toLong() else 0L
        feed(endsIn = left.coerceAtLeast(0))
    }
    private val look = Runnable { changed() }
    private const val ASK_MS = 5000L
    private const val FEED_NOTE = 4
    private val prefs get() = Bridge.app.getSharedPreferences("feed", Context.MODE_PRIVATE)

    // Between two songs nothing but the one asked for should be heard (a player may answer a search with a different
    // song, or start one of its own): the music is muted from the old song's end until the right title shows.
    private var muted = false
    private val muteNow = Runnable { mute(true) }

    private fun mute(on: Boolean) {
        Bridge.h.removeCallbacks(muteNow)
        if (on == muted) return
        val am = Bridge.app.getSystemService(AudioManager::class.java)
        // Already silent by the user's doing: leave it, or unmuting would turn the sound on.
        if (on && (am.isStreamMute(AudioManager.STREAM_MUSIC) || am.getStreamVolume(AudioManager.STREAM_MUSIC) == 0)) return
        muted = on
        prefs.edit().putBoolean("muted", on).apply()
        try { am.adjustStreamVolume(AudioManager.STREAM_MUSIC, if (on) AudioManager.ADJUST_MUTE else AudioManager.ADJUST_UNMUTE, 0) } catch (_: Exception) {}
    }

    /** The app died between two songs: the phone must not stay silent. */
    private fun unmuteLeftover() {
        if (prefs.getBoolean("muted", false)) { muted = true; mute(false) }
    }

    /** How long before a song's end this player has to be asked for the next one: what it took the last times. */
    private fun lead(pkg: String) = prefs.getLong("lead.$pkg", 500).coerceIn(300, 2500)

    private fun startFeeding(pkg: String, title: String) {
        fed = pendingQueue.toMutableList()
        pendingQueue = emptyList()
        fedPkg = pkg; fedTitle = title; asking = null; askedItem = null; missed = ""; misses = 0
        fedPos = 0; fedDur = 0; fedAt = 0; fedRate = 0f
        if (fed.isNotEmpty()) { note(); changed() } else fedPkg = ""
    }

    /** The Next button of the list's notification. */
    fun skipFed() { if (fedPkg.isNotEmpty() && fed.isNotEmpty() && asking == null) feed() }

    /** Also the Stop button of the list's notification. */
    fun stopFeeding() {
        fed = mutableListOf(); asking = null; askedItem = null; missed = ""; fedPkg = ""
        Bridge.h.removeCallbacks(feedNext); Bridge.h.removeCallbacks(look)
        mute(false)
        try { Bridge.app.getSystemService(NotificationManager::class.java).cancel(FEED_NOTE) } catch (_: Exception) {}
    }

    /** The list is this app's doing, so it says so, with a way to end it. */
    private fun note() {
        val ctx = Bridge.app
        BridgeService.channels(ctx)
        val stop = android.app.PendingIntent.getService(ctx, 2, Intent(ctx, BridgeService::class.java).setAction(BridgeService.ACTION_STOP_FEED),
            android.app.PendingIntent.FLAG_IMMUTABLE)
        // The player's own Next knows nothing of this list (and with one song loaded does nothing at all).
        val skip = android.app.PendingIntent.getService(ctx, 3, Intent(ctx, BridgeService::class.java).setAction(BridgeService.ACTION_NEXT_FEED),
            android.app.PendingIntent.FLAG_IMMUTABLE)
        val next = (askedItem ?: fed.firstOrNull())?.optString("t").orEmpty()
        val left = fed.size + if (asking != null) 1 else 0
        val n = Notification.Builder(ctx, MacMedia.CHANNEL)
            .setSmallIcon(R.drawable.ic_bridge)
            .setContentTitle("Queue from ${Bridge.ui.macName.ifEmpty { "your Mac" }}: $left more")
            .setContentText(if (next.isEmpty()) "" else "Next: $next")
            .addAction(Notification.Action.Builder(null, "Next", skip).build())
            .addAction(Notification.Action.Builder(null, "Stop", stop).build())
            .setOngoing(true).setOnlyAlertOnce(true)
            .build()
        try { ctx.getSystemService(NotificationManager::class.java).notify(FEED_NOTE, n) } catch (_: SecurityException) {}
    }

    /** Whether the player is the app in front, where a change of song is the user picking one. */
    private fun onScreen(pkg: String): Boolean {
        val ctx = Bridge.app
        if (!ctx.getSystemService(android.os.PowerManager::class.java).isInteractive) return false
        if (ctx.getSystemService(android.app.KeyguardManager::class.java).isKeyguardLocked) return false
        // Without the accessibility service there is no telling which app is in front: assume it is the player.
        return if (ClipWatcher.running) ClipWatcher.front == pkg else true
    }

    /**
     * Asks the player for the list's next song. `endsIn`: the current song still has that long to play;
     * null when it is being cut short anyway (Next), or is over.
     */
    private fun feed(endsIn: Long? = null) {
        Bridge.h.removeCallbacks(feedNext)
        val c = all.firstOrNull { it.packageName == fedPkg }
        if (c == null || fed.isEmpty()) { stopFeeding(); return }
        val e = fed.removeAt(0)
        askedItem = e
        askedAt = SystemClock.elapsedRealtime()
        timedAsk = endsIn != null
        asking = e.optString("t") to askedAt + ASK_MS
        if (endsIn == null) mute(true) else if (!muted) Bridge.h.postDelayed(muteNow, (endsIn - 60).coerceAtLeast(0))
        search(c, e.optString("t"), e.optString("a"), e.optString("al"))
        Bridge.h.removeCallbacks(look)
        Bridge.h.postDelayed(look, ASK_MS + 100)
        note()
    }

    private fun arrived(title: String, now: Long) {
        if (timedAsk && misses == 0) {
            val took = (now - askedAt).coerceIn(100, 4000)
            prefs.edit().putLong("lead.$fedPkg", (lead(fedPkg) * 6 + took * 4) / 10).apply()
        }
        asking = null; askedItem = null; missed = ""; misses = 0; fedTitle = title; fedAt = 0
        mute(false)
        if (fed.isEmpty()) try { Bridge.app.getSystemService(NotificationManager::class.java).cancel(FEED_NOTE) } catch (_: Exception) {} else note()
    }

    /** Follows the player while the list lasts. Called on every change of any player. */
    private fun tendFeed() {
        if (fedPkg.isEmpty()) return
        val now = SystemClock.elapsedRealtime()
        val c = all.firstOrNull { it.packageName == fedPkg } ?: run {
            // Between two songs a player's session may be gone for a moment (Symfonium's is): only a player that
            // stays away has quit.
            val a = asking
            if (a != null && now < a.second) { Bridge.h.removeCallbacks(look); Bridge.h.postDelayed(look, 500) } else stopFeeding()
            return
        }
        val title = c.metadata?.getString(MediaMetadata.METADATA_KEY_TITLE).orEmpty()
        val st = c.playbackState
        val playing = st?.state == PlaybackState.STATE_PLAYING

        asking?.let { (want, until) ->
            if (playing && same(title, want)) arrived(title, now)
            else if (playing && missed.isNotEmpty() && same(title, missed)) {
                // The song given up on arrived after all: it plays, and the one asked for since goes back in line.
                askedItem?.let { fed.add(0, it) }
                timedAsk = false
                arrived(title, now)
            }
            else {
                // Not in the player's library (nothing started), or it started something else instead: that song is
                // left out and the one after it is asked for.
                // For the first moments what plays may still be the player's own next song, begun before it got the request.
                val other = playing && title.isNotEmpty() && !same(title, fedTitle) && now - askedAt > 2000
                // Silent and not loading what was asked for: it isn't coming, no need to wait the full time.
                val loading = st?.state == PlaybackState.STATE_BUFFERING || st?.state == PlaybackState.STATE_CONNECTING || same(title, want)
                val dead = !playing && !loading && now - askedAt > 3500
                if (now < until && !other && !dead) {
                    Bridge.h.removeCallbacks(look); Bridge.h.postDelayed(look, 700)
                    return
                }
                asking = null; askedItem = null; missed = want
                if (++misses >= 5 || fed.isEmpty()) { stopFeeding(); return }
                feed()
                return
            }
        }

        if (!same(title, fedTitle)) {
            // Another song without being asked. At the very end of ours the player moved on by itself, and anywhere
            // else with the player not on screen someone pressed Next (headphones, lock screen): the list's next song
            // either way. With the player on screen someone chose that song, and the list is dropped.
            val was = fedPos + ((now - fedAt) * fedRate).toLong()
            val ended = fedAt > 0 && fedDur > 0 && was >= fedDur - 3000
            if (fed.isNotEmpty() && (ended || !onScreen(fedPkg))) feed() else stopFeeding()
            return
        }
        val dur = c.metadata?.getLong(MediaMetadata.METADATA_KEY_DURATION) ?: 0
        val rate = if (playing) (st?.playbackSpeed ?: 1f).let { if (it <= 0f) 1f else it } else 0f
        var pos = st?.position?.coerceAtLeast(0) ?: 0
        if (playing && st != null && st.lastPositionUpdateTime > 0) pos += ((now - st.lastPositionUpdateTime) * rate).toLong()
        Bridge.h.removeCallbacks(feedNext)
        if (!playing) {
            // Stopped at its end (a player with nothing else queued): carry on. Paused anywhere else: wait.
            if (fedAt > 0 && fedDur > 0 && fedRate > 0f && fedPos + ((now - fedAt) * fedRate).toLong() >= fedDur - 1500 && fed.isNotEmpty()) { feed(); return }
            fedPos = pos; fedDur = dur; fedAt = now; fedRate = 0f
            return
        }
        fedPos = pos; fedDur = dur; fedAt = now; fedRate = rate
        if (fed.isEmpty()) { stopFeeding(); return }         // the last song of the list plays: the player is on its own again
        // Ahead of the end by as long as this player takes, so the next song starts where this one stops.
        if (dur > 0) Bridge.h.postDelayed(feedNext, (((dur - pos) / rate).toLong() - lead(fedPkg)).coerceAtLeast(0))
    }

    /** What the current player has after the song that is playing; null when it doesn't show its queue to other apps. */
    fun upcoming(): JSONArray? {
        val c = current ?: return null
        // A list this app is feeding to the player is the queue.
        if (c.packageName == fedPkg && fed.isNotEmpty()) return JSONArray().also { out ->
            fed.forEach { out.put(JSONObject().put("t", it.optString("t")).put("a", it.optString("a"))) }
        }
        val title = c.metadata?.getString(MediaMetadata.METADATA_KEY_TITLE).orEmpty()
        val shown = shownQueue(c, title)
        val ours = if (c.packageName == SYMFONIUM) givenAfter(title) else null
        val pick = pickQueue(shown?.map { it.first }, ours?.map { it.optString("t") }, ::same)
        Log.i("GoobLink", "queue: player shows ${shown?.size ?: -1} after the playing one, this app gave ${ours?.size ?: -1}, " +
            "sending ${if (pick == QueuePick.GIVEN) "what it gave" else "what the player shows"}")
        return when (pick) {
            QueuePick.GIVEN -> JSONArray().also { out -> ours!!.forEach { out.put(JSONObject().put("t", it.optString("t")).put("a", it.optString("a"))) } }
            QueuePick.SHOWN -> JSONArray().also { out -> shown!!.forEach { out.put(JSONObject().put("t", it.first).put("a", it.second)) } }
            QueuePick.NONE -> null
        }
    }

    /**
     * The songs after the playing one in the queue the player shows other apps, as (title, subtitle); null when
     * it shows none, empty when there is no telling which entry plays.
     */
    private fun shownQueue(c: MediaController, title: String): List<Pair<String, String>>? {
        val q = c.queue?.takeIf { it.isNotEmpty() } ?: return null
        val active = c.playbackState?.activeQueueItemId ?: -1
        var at = q.indexOfFirst { it.queueId == active }
        if (at < 0) at = q.indexOfFirst { same(it.description.title?.toString().orEmpty(), title) }
        if (at < 0) return emptyList()   // no telling which of them is playing
        val out = mutableListOf<Pair<String, String>>()
        // A song twice in a row is a player having matched one name to two entries of its library (Symfonium does).
        var last = ""
        q.drop(at + 1).take(100).forEach {
            val t = it.description.title?.toString().orEmpty()
            val a = it.description.subtitle?.toString().orEmpty()
            if (t.isNotEmpty() && "$t|$a" != last) out.add(t to a)
            last = "$t|$a"
        }
        return out
    }

    /** What the last hand-over gave the player after the song now playing; null when that song isn't one of them. */
    private fun givenAfter(title: String): List<JSONObject>? {
        // From where the player was last seen in the list, so a song that comes twice is found at its later place.
        var k = given.withIndex().indexOfFirst { (i, e) -> i >= givenAt && same(e.optString("t"), title) }
        if (k < 0) k = given.indexOfFirst { same(it.optString("t"), title) }
        if (k < 0) { given = mutableListOf(); givenAt = 0; return null }    // the player has moved on to something else
        givenAt = k
        return given.drop(k + 1).take(100)
    }

    /**
     * Which queue to send: what the player shows, unless what this app gave it is longer and agrees with it (the
     * player shows a queue that is out of date, or only part of it). Pure, for the unit test.
     */
    enum class QueuePick { SHOWN, GIVEN, NONE }

    fun pickQueue(shown: List<String>?, given: List<String>?, same: (String, String) -> Boolean): QueuePick {
        if (given.isNullOrEmpty() || (shown != null && shown.size >= given.size)) return if (shown == null) QueuePick.NONE else QueuePick.SHOWN
        if (shown.isNullOrEmpty()) return QueuePick.GIVEN
        // The player may have left out songs it couldn't find: most of what it shows must be among what was given.
        val window = given.take(shown.size + 10)
        val agree = shown.count { s -> window.any { same(it, s) } }
        return if (agree * 10 >= shown.size * 7) QueuePick.GIVEN else QueuePick.SHOWN
    }

    /**
     * The same title, allowing for what players add to one: "Stay" and "Stay (feat. X)" or "Home - Remastered".
     * Never for empty titles, and one inside the other only when both are long enough to mean something.
     */
    private fun same(a: String, b: String): Boolean {
        fun n(s: String) = s.lowercase().filter { it.isLetterOrDigit() }
        fun core(s: String) = n(s.replace(Regex("\\(.*?\\)|\\[.*?\\]"), " ").substringBefore(" - "))
        val x = n(a); val y = n(b)
        if (x.isEmpty() || y.isEmpty()) return false
        if (x == y || (minOf(x.length, y.length) >= 5 && (x.contains(y) || y.contains(x)))) return true
        val cx = core(a); val cy = core(b)
        return cx.isNotEmpty() && cx == cy
    }

    fun jpeg(src: Bitmap, max: Int = 256): ByteArray {
        val scale = max.toFloat() / maxOf(src.width, src.height)
        val b = if (scale < 1f) Bitmap.createScaledBitmap(src, (src.width * scale).toInt().coerceAtLeast(1), (src.height * scale).toInt().coerceAtLeast(1), true) else src
        val sw = if (b.config == Bitmap.Config.HARDWARE) b.copy(Bitmap.Config.ARGB_8888, false) else b
        return ByteArrayOutputStream().also { sw.compress(Bitmap.CompressFormat.JPEG, 72, it) }.toByteArray()
    }

    fun md5(b: ByteArray): String =
        MessageDigest.getInstance("MD5").digest(b).take(8).joinToString("") { "%02x".format(it) }
}

/**
 * What is playing on the Mac, shown on the phone as a media player (in the notification shade and on the
 * lock screen) whose buttons control the Mac.
 */
object MacMedia {
    const val CHANNEL = "mac_media"
    private const val NOTE_ID = 3

    private var session: MediaSession? = null
    private var last: JSONObject? = null
    private var artHash = ""
    private var art: Bitmap? = null

    private const val STEP_ASIDE_MS = 30_000L
    private var pausedSince = 0L
    private val stepAside = Runnable { release() }

    private fun cmd(c: String) = Bridge.send(Bridge.msg("mcmd").put("cmd", c))

    /** Which of the Mac's players is shown here ("" = whatever is playing there). */
    fun select(pkg: String) = Bridge.send(Bridge.msg("mcmd").put("cmd", "select").put("pkg", pkg))

    fun toggle() = cmd("toggle")
    fun next() = cmd("next")
    fun prev() = cmd("prev")

    fun update(m: JSONObject) {
        if (m.optString("title").isEmpty()) { clear(); return }
        last = m
        val want = m.optString("art")
        if (want != artHash) {
            artHash = want; art = null
            if (want.isNotEmpty()) Bridge.send(Bridge.msg("art_req").put("hash", want))
        }
        show()
    }

    fun art(hash: String, bytes: ByteArray) {
        if (hash != artHash) return
        art = BitmapFactory.decodeByteArray(bytes, 0, bytes.size)
        show()
    }

    /** Called when the "show on phone" switch changes. */
    fun settingChanged() { if (last != null) show() }

    fun clear() {
        last = null; artHash = ""; art = null; pausedSince = 0L
        Bridge.h.removeCallbacks(stepAside)
        release()
        if (Bridge.ui.macMedia != null) Bridge.setUi { it.copy(macMedia = null) }
    }

    private fun release() {
        session?.let { it.isActive = false; it.release() }
        session = null
        Bridge.app.getSystemService(NotificationManager::class.java).cancel(NOTE_ID)
    }

    private fun show() {
        val m = last ?: return
        val title = m.optString("title"); val artist = m.optString("artist")
        val playing = m.optBoolean("playing")
        val list = m.optJSONArray("sessions")
        val sessions = (0 until (list?.length() ?: 0)).mapNotNull { i -> list?.optJSONObject(i)?.let { it.optString("pkg") to it.optString("app") } }
        Bridge.setUi { it.copy(macMedia = MacMediaState(title, artist, m.optString("app"), playing, art, sessions, m.optString("sel"))) }
        if (!Bridge.store.macMediaOnPhone) { release(); return }
        // Paused on the Mac for a while: step aside, so the phone's own player is "what's playing" again (its
        // controls come back in the shade, on the lock screen and on headphones). Back the moment the Mac plays.
        val now = SystemClock.elapsedRealtime()
        Bridge.h.removeCallbacks(stepAside)
        if (playing) pausedSince = 0L
        else {
            if (pausedSince == 0L) pausedSince = now
            if (now - pausedSince >= STEP_ASIDE_MS) { release(); return }
            Bridge.h.postDelayed(stepAside, STEP_ASIDE_MS - (now - pausedSince))
        }

        val s = session ?: MediaSession(Bridge.app, "GoobLinkMac").also {
            it.setCallback(object : MediaSession.Callback() {
                override fun onPlay() = cmd("play")
                override fun onPause() = cmd("pause")
                override fun onSkipToNext() = cmd("next")
                override fun onSkipToPrevious() = cmd("prev")
                override fun onSeekTo(pos: Long) { Bridge.send(Bridge.msg("mcmd").put("cmd", "seek").put("pos", pos)) }
            }, Bridge.h)
            session = it
        }
        val md = MediaMetadata.Builder()
            .putString(MediaMetadata.METADATA_KEY_TITLE, title)
            .putString(MediaMetadata.METADATA_KEY_ARTIST, artist)
            .putString(MediaMetadata.METADATA_KEY_ALBUM, m.optString("album"))
            .putLong(MediaMetadata.METADATA_KEY_DURATION, m.optLong("dur"))
        art?.let { md.putBitmap(MediaMetadata.METADATA_KEY_ALBUM_ART, it) }
        s.setMetadata(md.build())
        s.setPlaybackState(PlaybackState.Builder()
            .setActions(PlaybackState.ACTION_PLAY or PlaybackState.ACTION_PAUSE or PlaybackState.ACTION_PLAY_PAUSE or
                PlaybackState.ACTION_SKIP_TO_NEXT or PlaybackState.ACTION_SKIP_TO_PREVIOUS or PlaybackState.ACTION_SEEK_TO)
            .setState(if (playing) PlaybackState.STATE_PLAYING else PlaybackState.STATE_PAUSED, m.optLong("pos"),
                if (playing) m.optDouble("rate", 1.0).toFloat().let { if (it <= 0f) 1f else it } else 0f)
            .build())
        s.isActive = true

        val n = Notification.Builder(Bridge.app, CHANNEL)
            .setSmallIcon(R.drawable.ic_bridge)
            .setContentTitle(title)
            .setContentText(artist)
            .setSubText(Bridge.ui.macName.ifEmpty { "Mac" })
            .setLargeIcon(art)
            .setStyle(Notification.MediaStyle().setMediaSession(s.sessionToken))
            .setVisibility(Notification.VISIBILITY_PUBLIC)
            .setOngoing(playing)
            .setOnlyAlertOnce(true)
            .build()
        try { Bridge.app.getSystemService(NotificationManager::class.java).notify(NOTE_ID, n) } catch (_: SecurityException) {}
    }
}
