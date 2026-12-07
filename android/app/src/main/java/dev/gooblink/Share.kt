// The share-sheet targets: "Send to Computer" (text to the computer's clipboard), "Open on Computer" (a link) and
// "Send File to Computer". They are exported, so any app on the phone can start them with an explicit intent, not
// only the share sheet. So nothing leaves on an intent alone: what was handed over is checked (no `file:` paths, no
// GoobLink's own files, limits on size and count) and, while Files › "Ask before sending to the computer" is on (the
// default), shown in a small dialog with Send and Cancel first.

package dev.gooblink

import android.content.Context
import android.content.Intent
import android.net.Uri
import android.os.Bundle
import android.os.ParcelFileDescriptor
import android.provider.OpenableColumns
import android.widget.Toast
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import dev.goob.kit.ButtonVariant
import dev.goob.kit.GoobAccent
import dev.goob.kit.GoobButton
import dev.goob.kit.GoobDialog
import dev.goob.kit.GoobSpacing
import dev.goob.kit.GoobSuiteTheme
import dev.goob.kit.GoobTheme
import dev.goob.kit.GoobType
import dev.goob.kit.ThemeStore
import java.io.File

/** What a share would send, as the confirmation shows it. */
sealed class Outgoing {
    data class Text(val text: String) : Outgoing()
    data class Link(val url: String) : Outgoing()
    data class Files(val names: List<String>) : Outgoing()
}

/** The checks on what another app hands over, kept apart from Android's classes where they can be, for the tests. */
object ShareRules {
    /** Text for the clipboard: the computer's side takes no more (longer text was cut there before). */
    const val MAX_TEXT = 32_000
    /** A web address. */
    const val MAX_URL = 8_192
    /** Files in one share. */
    const val MAX_FILES = 20

    /** Why the text can't go, or null when it can. */
    fun textProblem(text: CharSequence?): String? = when {
        text.isNullOrEmpty() -> "Nothing to send"
        text.length > MAX_TEXT -> "Too long to send (at most ${"%,d".format(MAX_TEXT)} characters)"
        else -> null
    }

    fun urlProblem(url: String?): String? = when {
        url == null -> "No web address in that"
        url.length > MAX_URL -> "That web address is too long"
        else -> null
    }

    /**
     * Why these files can't go, or null when they can. Only `content:` addresses of other apps are taken: a `file:`
     * path would be read with GoobLink's own rights (its private files among them), and so would GoobLink's own
     * providers. `ownAuthorities` are those providers' authorities.
     */
    fun filesProblem(uris: List<Uri>, ownAuthorities: Set<String>): String? = when {
        uris.isEmpty() -> "Nothing to send"
        uris.size > MAX_FILES -> "Too many files: at most $MAX_FILES at a time"
        uris.any { !uriAllowed(it, ownAuthorities) } -> "GoobLink can't send files from there"
        else -> null
    }

    fun uriAllowed(uri: Uri, ownAuthorities: Set<String>): Boolean {
        if (uri.scheme?.lowercase() != "content") return false
        val auth = uri.authority?.lowercase() ?: return false
        // An authority can carry user info ("0@media"); the provider is what follows it.
        val provider = auth.substringAfterLast('@')
        return provider.isNotEmpty() && ownAuthorities.none { it.lowercase() == provider }
    }

    /** Whether an open file's real path lies inside one of the app's private folders. */
    fun insidePrivate(path: String?, privateDirs: List<String>): Boolean {
        if (path == null) return false
        val p = path.trimEnd('/')
        return privateDirs.any { d -> val dir = d.trimEnd('/'); dir.isNotEmpty() && (p == dir || p.startsWith("$dir/")) }
    }

    /** The first lines of a text, for the confirmation: at most three lines and 240 characters. */
    fun preview(text: String): String {
        val lines = text.trim().lines().filter { it.isNotBlank() }
        var s = lines.take(3).joinToString("\n").let { if (it.length > 240) it.take(240).trimEnd() + "…" else it }
        if (lines.size > 3 && !s.endsWith("…")) s += "\n…"
        return s
    }

    /** The file names, for the confirmation: the first five and how many more. */
    fun fileList(names: List<String>): String {
        val shown = names.take(5).joinToString("\n")
        return if (names.size > 5) "$shown\nand ${names.size - 5} more" else shown
    }
}

/** The authorities of GoobLink's own content providers, read from the installed app (the manifest's, at least). */
fun ownAuthorities(ctx: Context): Set<String> {
    val listed = try {
        @Suppress("DEPRECATION")
        ctx.packageManager.getPackageInfo(ctx.packageName, android.content.pm.PackageManager.GET_PROVIDERS).providers
            ?.flatMap { it.authority.orEmpty().split(';') }.orEmpty()
    } catch (_: Exception) { emptyList() }
    return (listed + "${ctx.packageName}.files").filter { it.isNotBlank() }.toSet()
}

/** The app's private folders, as written and as the system resolves them. */
fun privateDirs(ctx: Context): List<String> {
    val dirs = listOfNotNull(ctx.applicationInfo.dataDir, ctx.applicationInfo.deviceProtectedDataDir, ctx.filesDir?.parent,
        ctx.cacheDir?.parent, "/data/data/${ctx.packageName}", "/data/user/0/${ctx.packageName}", "/data/user_de/0/${ctx.packageName}")
    return dirs.flatMap { listOf(it, try { File(it).canonicalPath } catch (_: Exception) { it }) }.distinct()
}

/** The path an open file really has, from /proc (null where it can't be told). */
fun realPath(fd: ParcelFileDescriptor): String? = try {
    android.system.Os.readlink("/proc/self/fd/${fd.fd}")
} catch (_: Exception) { null }

/** What the confirmation says, for each kind of share. */
fun confirmText(what: Outgoing): Pair<String, String> = when (what) {
    is Outgoing.Text -> "Send to the computer?" to "This text goes to the computer's clipboard:"
    is Outgoing.Link -> "Open on the computer?" to "This page opens on the computer:"
    is Outgoing.Files -> (if (what.names.size == 1) "Send this file to the computer?" else "Send ${what.names.size} files to the computer?") to
        "Saved in the computer's downloads:"
}

/** The confirmation in GoobKit's look: what will go, quoted in the dialog, then Cancel and Send. */
@Composable
fun ShareSheet(what: Outgoing, cancel: () -> Unit, send: () -> Unit) {
    val (title, lead) = confirmText(what)
    val body = when (what) {
        is Outgoing.Text -> ShareRules.preview(what.text)
        is Outgoing.Link -> what.url
        is Outgoing.Files -> ShareRules.fileList(what.names)
    }
    val c = GoobTheme.colors
    GoobDialog(title, lead, cancel, content = {
        Column(Modifier.heightIn(max = 220.dp).verticalScroll(rememberScrollState())) {
            Text(body, Modifier.padding(end = GoobSpacing.s4), style = GoobType.base.copy(fontSize = 15.sp, lineHeight = 21.sp),
                color = c.text, maxLines = 12, overflow = TextOverflow.Ellipsis)
        }
    }) {
        GoobButton("Cancel", cancel)
        GoobButton("Send", send, ButtonVariant.Primary)
    }
}

/**
 * The base of the three share targets: checks what came, then either asks (the switch on) or goes straight on.
 * Each subclass reads its intent in `prepare` (a problem ends it with a toast) and sends in `deliver`.
 */
abstract class ShareTarget : ComponentActivity() {
    /** What would go, or a message for the toast that ends the activity. */
    protected abstract fun prepare(intent: Intent): Result
    /** Sends it; returns the toast's message. */
    protected abstract fun deliver(): String

    sealed class Result {
        data class Ask(val what: Outgoing) : Result()
        data class Stop(val message: String) : Result()
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        // Another app can't draw over the question to get Send pressed.
        try { window.setHideOverlayWindows(true) } catch (_: Exception) {}
        window.decorView.filterTouchesWhenObscured = true
        val r = if (!Bridge.ui.ready) Result.Stop("Your computer isn't connected") else prepare(intent ?: Intent())
        when {
            r is Result.Stop -> end(r.message)
            !Bridge.store.askBeforeSharing -> end(send())
            else -> {
                val what = (r as Result.Ask).what
                val theme = ThemeStore(this)
                setContent {
                    GoobSuiteTheme(theme.choice, GoobAccent.Teal, Bridge.computerColour) {
                        ShareSheet(what, cancel = { cancelled() }, send = { end(send()) })
                    }
                }
            }
        }
    }

    private fun send(): String = if (!Bridge.ui.ready) "Your computer isn't connected" else deliver()

    protected open fun cancelled() { finish(); overridePendingTransition(0, 0) }

    private fun end(message: String) {
        Toast.makeText(this, message, Toast.LENGTH_SHORT).show()
        finish()
    }
}

/** "Send to Computer" in the share sheet: shared text to the computer's clipboard. */
class ClipActivity : ShareTarget() {
    private var text = ""

    override fun prepare(intent: Intent): Result {
        if (intent.action != Intent.ACTION_SEND) return Result.Stop("Nothing to send")
        val t = intent.getCharSequenceExtra(Intent.EXTRA_TEXT)
        ShareRules.textProblem(t)?.let { return Result.Stop(it) }
        text = t.toString()
        return Result.Ask(Outgoing.Text(text))
    }

    override fun deliver() = if (Bridge.sendClip(text)) "Sent to the computer" else "Couldn't send"
}

/** "Open on Computer" in the share sheet. */
class OpenOnMacActivity : ShareTarget() {
    private var url = ""

    override fun prepare(intent: Intent): Result {
        val shared = if (intent.action == Intent.ACTION_SEND) intent.getCharSequenceExtra(Intent.EXTRA_TEXT) else null
        val u = Links.firstUrl(shared)
        ShareRules.urlProblem(u)?.let { return Result.Stop(it) }
        url = u!!
        return Result.Ask(Outgoing.Link(url))
    }

    override fun deliver(): String {
        Bridge.send(Bridge.msg("open").put("url", Links.atYouTubePosition(url)))
        return "Opening on the computer"
    }
}

/** "Send File to Computer" in the share sheet, for one file or several. */
class SendFileActivity : ShareTarget() {
    private class Picked(val uri: Uri, val name: String, val fd: ParcelFileDescriptor)
    private val picked = mutableListOf<Picked>()
    private var type: String? = null

    override fun prepare(intent: Intent): Result {
        val uris = when (intent.action) {
            Intent.ACTION_SEND -> listOfNotNull(intent.getParcelableExtra(Intent.EXTRA_STREAM, Uri::class.java))
            Intent.ACTION_SEND_MULTIPLE -> intent.getParcelableArrayListExtra(Intent.EXTRA_STREAM, Uri::class.java).orEmpty()
            else -> emptyList()
        }
        ShareRules.filesProblem(uris, ownAuthorities(this))?.let { return Result.Stop(it) }
        type = intent.type
        val dirs = privateDirs(this)
        for (uri in uris) {
            // Opened now and kept open until it is sent, so the file checked is the file that goes.
            val fd = try { contentResolver.openFileDescriptor(uri, "r") } catch (_: Exception) { null }
            if (fd == null) { release(); return Result.Stop("Couldn't read that file") }
            if (ShareRules.insidePrivate(realPath(fd), dirs)) {
                try { fd.close() } catch (_: Exception) {}
                release(); return Result.Stop("GoobLink can't send files from there")
            }
            picked += Picked(uri, nameOf(uri), fd)
        }
        return Result.Ask(Outgoing.Files(picked.map { it.name }))
    }

    private fun nameOf(uri: Uri): String = try {
        contentResolver.query(uri, arrayOf(OpenableColumns.DISPLAY_NAME), null, null, null)?.use {
            if (it.moveToFirst()) it.getString(0) else null
        }
    } catch (_: Exception) { null } ?: uri.lastPathSegment?.substringAfterLast('/') ?: "From phone"

    override fun deliver(): String {
        val n = picked.size
        // Several at once are one batch: one notification, cancelled as a whole.
        val batch = if (n > 1) java.util.UUID.randomUUID().toString().uppercase() else null
        picked.forEachIndexed { i, it -> Transfers.offer(it.uri, type, held = it.fd, batch = batch, n = i + 1, of = n) }
        picked.clear()
        return if (n == 1) "Sending to the computer" else "Sending $n files to the computer"
    }

    private fun release() { picked.forEach { try { it.fd.close() } catch (_: Exception) {} }; picked.clear() }

    override fun onDestroy() { release(); super.onDestroy() }
}
