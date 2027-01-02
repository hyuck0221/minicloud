package org.minicloud.android

import java.io.ByteArrayOutputStream
import kotlinx.coroutines.runBlocking
import org.json.JSONArray
import org.json.JSONObject
import org.junit.Assert.*
import org.junit.Test

class AndroidReleaseTest {
    private val sha = "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"

    private fun release(tag: String, digest: String = "sha256:$sha") =
        JSONObject()
            .put("tag_name", tag)
            .put(
                "assets",
                JSONArray()
                    .put(
                        JSONObject()
                            .put("id", 2345L)
                            .put("name", "minicloud-android.apk")
                            .put("state", "uploaded")
                            .put("size", 3)
                            .put("digest", digest)
                    ),
            )

    @Test
    fun numericOrderingAndLegacyCodes() {
        assertEquals(5, androidVersionCode("0.0.0"))
        assertEquals(305, androidVersionCode("0.0.300"))
        assertEquals(1_002_015, androidVersionCode("1.2.10"))
        assertTrue(androidVersionCode("0.10.0")!! > androidVersionCode("0.9.999")!!)
        assertEquals(1_000_000_004, androidVersionCode("999.999.999"))
        for (v in listOf("1.00.0", "1.2", "1.0.0-rc1", "0.1000.7", "0.1.-1", "v1.2.3", "1.0.0/")) {
            assertNull(v, androidVersionCode(v))
        }
    }

    @Test
    fun newestPublicAndroidTagAcrossPages() {
        val a =
            JSONArray()
                .put(release("host/v10.0.0"))
                .put(release("android/v9.9.9").put("draft", true))
                .put(release("android/v8.0.0").put("prerelease", true))
                .put(release("android/v2.3.5-rc1"))
                .put(release("android/v2.3.4"))
        val b = JSONArray().put(release("android/v2.3.14")).put(release("android/v1.0.0"))
        assertEquals(AndroidRelease("2.3.14", 2345, 3, sha), latestAndroidRelease(sequenceOf(a, b)))
    }

    @Test
    fun rejectMissingAssetAndMissingIntegrityMetadata() {
        val older = release("android/v1.0.0")
        for (next in
            listOf(
                release("android/v2.0.0", ""),
                release("android/v2.0.0", "sha256:123"),
                release("android/v2.0.0").put("assets", JSONArray()),
            )) {
            assertThrows(IllegalStateException::class.java) {
                latestAndroidRelease(sequenceOf(JSONArray().put(older).put(next)))
            }
        }
        assertThrows(IllegalStateException::class.java) {
            latestAndroidRelease(sequenceOf(JSONArray().put(release("host/v1.0.0"))))
        }
    }

    @Test
    fun rejectTamperedAndPartialDownloads() {
        val update = AndroidRelease("2.3.14", 2345, 3, sha)
        fun copy(text: String) = runBlocking {
            val out = ByteArrayOutputStream()
            update.verifyAndCopy(text.byteInputStream(), out)
            out.toString("UTF-8")
        }
        assertEquals("abc", copy("abc"))
        for (bad in listOf("", "ab", "abd", "abcd")) {
            assertThrows(IllegalStateException::class.java) { copy(bad) }
        }
    }
}
