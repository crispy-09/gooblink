package dev.gooblink

import android.content.Intent
import android.net.Uri
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.Robolectric
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config
import org.robolectric.shadows.ShadowLooper
import org.robolectric.shadows.ShadowToast

/**
 * The share-sheet targets (Share.kt): what another app hands over is checked, and nothing goes on an intent alone
 * while "Ask before sending to the computer" is on.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class ShareTest {
    private val app get() = RuntimeEnvironment.getApplication()
    private val own = setOf("dev.gooblink.files")

    @Before fun connected() { Bridge.setUi { it.copy(ready = true) }; Bridge.store.askBeforeSharing = true }
    @After fun reset() { Bridge.setUi { it.copy(ready = false) }; Bridge.store.askBeforeSharing = true }

    // ---- the rules ----

    @Test fun textLimits() {
        assertEquals("Nothing to send", ShareRules.textProblem(""))
        assertNull(ShareRules.textProblem("x".repeat(ShareRules.MAX_TEXT)))
        assertTrue(ShareRules.textProblem("x".repeat(ShareRules.MAX_TEXT + 1))!!.startsWith("Too long"))
        assertNull(ShareRules.urlProblem("https://example.com/"))
        assertEquals("No web address in that", ShareRules.urlProblem(null))
        assertEquals("That web address is too long", ShareRules.urlProblem("https://example.com/" + "a".repeat(ShareRules.MAX_URL)))
    }

    @Test fun onlyOtherAppsContent() {
        assertTrue(ShareRules.uriAllowed(Uri.parse("content://media/external/images/media/12"), own))
        assertTrue(ShareRules.uriAllowed(Uri.parse("content://0@media/external/images/media/12"), own))
        assertFalse(ShareRules.uriAllowed(Uri.parse("file:///data/data/dev.gooblink/shared_prefs/bridge.xml"), own))
        assertFalse(ShareRules.uriAllowed(Uri.parse("FILE:///sdcard/a.jpg"), own))
        assertFalse(ShareRules.uriAllowed(Uri.parse("/data/data/dev.gooblink/files/x"), own))
        assertFalse(ShareRules.uriAllowed(Uri.parse("content://dev.gooblink.files/clip/a.png"), own))
        assertFalse(ShareRules.uriAllowed(Uri.parse("content://DEV.GOOBLINK.FILES/clip/a.png"), own))
        assertFalse(ShareRules.uriAllowed(Uri.parse("content://0@dev.gooblink.files/clip/a.png"), own))
        assertFalse(ShareRules.uriAllowed(Uri.parse("https://example.com/a.jpg"), own))
    }

    @Test fun fileCount() {
        val one = Uri.parse("content://media/external/images/media/1")
        assertNull(ShareRules.filesProblem(List(ShareRules.MAX_FILES) { one }, own))
        assertTrue(ShareRules.filesProblem(List(ShareRules.MAX_FILES + 1) { one }, own)!!.startsWith("Too many files"))
        assertEquals("Nothing to send", ShareRules.filesProblem(emptyList(), own))
        assertEquals("GoobLink can't send files from there",
            ShareRules.filesProblem(listOf(one, Uri.parse("file:///sdcard/a.jpg")), own))
    }

    @Test fun privateFolders() {
        val dirs = listOf("/data/user/0/dev.gooblink", "/data/data/dev.gooblink/")
        assertTrue(ShareRules.insidePrivate("/data/user/0/dev.gooblink/shared_prefs/bridge.xml", dirs))
        assertTrue(ShareRules.insidePrivate("/data/data/dev.gooblink", dirs))
        assertFalse(ShareRules.insidePrivate("/data/user/0/dev.gooblinkother/a", dirs))
        assertFalse(ShareRules.insidePrivate("/storage/emulated/0/DCIM/a.jpg", dirs))
        assertFalse(ShareRules.insidePrivate(null, dirs))
        // The real folders of this app are among them, as written and resolved.
        val mine = privateDirs(app)
        assertTrue(ShareRules.insidePrivate(app.filesDir.canonicalPath + "/x", mine))
        assertTrue(ShareRules.insidePrivate(app.cacheDir.absolutePath + "/clip/a.png", mine))
    }

    @Test fun ownProvidersKnown() {
        assertTrue("dev.gooblink.files" in ownAuthorities(app))
    }

    @Test fun previews() {
        assertEquals("one\ntwo\nthree\n…", ShareRules.preview("one\n\ntwo\nthree\nfour"))
        assertEquals("x".repeat(240) + "…", ShareRules.preview("x".repeat(500)))
        assertEquals("a\nb", ShareRules.fileList(listOf("a", "b")))
        assertEquals("1\n2\n3\n4\n5\nand 2 more", ShareRules.fileList((1..7).map { "$it" }))
    }

    // ---- the activities ----

    private fun share(text: String) = Intent(Intent.ACTION_SEND).setType("text/plain").putExtra(Intent.EXTRA_TEXT, text)

    @Test fun textWaitsForSend() {
        val a = Robolectric.buildActivity(ClipActivity::class.java, share("hello")).setup().get()
        ShadowLooper.idleMainLooper()
        assertFalse("asks instead of sending", a.isFinishing)
        assertNull(ShadowToast.getTextOfLatestToast())
    }

    @Test fun textWithoutAsking() {
        Bridge.store.askBeforeSharing = false
        val a = Robolectric.buildActivity(ClipActivity::class.java, share("hello")).setup().get()
        assertTrue(a.isFinishing)
        assertEquals("Sent to the computer", ShadowToast.getTextOfLatestToast())
    }

    @Test fun tooMuchTextRefusedEvenWithoutAsking() {
        Bridge.store.askBeforeSharing = false
        val a = Robolectric.buildActivity(ClipActivity::class.java, share("x".repeat(ShareRules.MAX_TEXT + 1))).setup().get()
        assertTrue(a.isFinishing)
        assertTrue(ShadowToast.getTextOfLatestToast().startsWith("Too long"))
    }

    @Test fun clipTargetIgnoresOtherActions() {
        // The old tile/auto actions don't send the clipboard through the exported activity any more.
        val a = Robolectric.buildActivity(ClipActivity::class.java, Intent(ClipStopOver.ACTION_AUTO)).setup().get()
        assertTrue(a.isFinishing)
        assertEquals("Nothing to send", ShadowToast.getTextOfLatestToast())
    }

    @Test fun linkWaitsForSend() {
        val a = Robolectric.buildActivity(OpenOnMacActivity::class.java, share("A page\nhttps://example.com/x")).setup().get()
        assertFalse(a.isFinishing)
        assertNull(ShadowToast.getTextOfLatestToast())
    }

    @Test fun linkOnlyFromShare() {
        // A bare VIEW intent (not offered in the manifest) carries nothing that is sent.
        val a = Robolectric.buildActivity(OpenOnMacActivity::class.java, Intent(Intent.ACTION_VIEW, Uri.parse("https://example.com"))).setup().get()
        assertTrue(a.isFinishing)
        assertEquals("No web address in that", ShadowToast.getTextOfLatestToast())
    }

    private fun files(vararg uris: Uri) = Intent(Intent.ACTION_SEND_MULTIPLE).setType("image/*")
        .putParcelableArrayListExtra(Intent.EXTRA_STREAM, ArrayList(uris.toList()))

    @Test fun fileUrisRefused() {
        Bridge.store.askBeforeSharing = false
        val a = Robolectric.buildActivity(SendFileActivity::class.java,
            files(Uri.parse("file:///data/data/dev.gooblink/shared_prefs/bridge.xml"))).setup().get()
        assertTrue(a.isFinishing)
        assertEquals("GoobLink can't send files from there", ShadowToast.getTextOfLatestToast())
    }

    @Test fun ownProviderRefused() {
        Bridge.store.askBeforeSharing = false
        val a = Robolectric.buildActivity(SendFileActivity::class.java,
            Intent(Intent.ACTION_SEND).setType("image/png").putExtra(Intent.EXTRA_STREAM, Uri.parse("content://dev.gooblink.files/clip/a.png"))).setup().get()
        assertTrue(a.isFinishing)
        assertEquals("GoobLink can't send files from there", ShadowToast.getTextOfLatestToast())
    }

    @Test fun tooManyFilesRefused() {
        val a = Robolectric.buildActivity(SendFileActivity::class.java,
            files(*Array(ShareRules.MAX_FILES + 1) { Uri.parse("content://media/external/images/media/$it") })).setup().get()
        assertTrue(a.isFinishing)
        assertTrue(ShadowToast.getTextOfLatestToast().startsWith("Too many files"))
    }

    @Test fun notConnected() {
        Bridge.setUi { it.copy(ready = false) }
        val a = Robolectric.buildActivity(ClipActivity::class.java, share("hello")).setup().get()
        assertTrue(a.isFinishing)
        assertEquals("Your computer isn't connected", ShadowToast.getTextOfLatestToast())
    }

    @Test fun stopOverNotExported() {
        val info = app.packageManager.getActivityInfo(android.content.ComponentName(app, ClipStopOver::class.java), 0)
        assertFalse(info.exported)
    }
}
