package org.minicloud.android

import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import androidx.core.content.FileProvider
import java.io.*
import java.security.MessageDigest
import java.util.concurrent.TimeUnit
import kotlinx.coroutines.*
import okhttp3.*
import org.json.*

class UpdateProvider : FileProvider()

private const val releases = "https://api.github.com/repos/hyuck0221/minicloud/releases"
private const val apk = "minicloud-android.apk"
private val stable = Regex("""(0|[1-9][0-9]{0,2})(\.(0|[1-9][0-9]{0,2})){2}""")

// Keep the numeric ordering and legacy offset in sync with android/build.gradle.
internal fun androidVersionCode(version: String): Int? =
    if (version.matches(stable))
        5 + version.split('.').fold(0) { n, part -> n * 1000 + part.toInt() }
    else null

internal data class AndroidRelease(
    val version: String,
    val assetID: Long,
    val size: Long,
    val digest: String,
) {
    val code = requireNotNull(androidVersionCode(version))

    suspend fun verifyAndCopy(input: InputStream, out: OutputStream) {
        val hash = MessageDigest.getInstance("SHA-256")
        val chunk = ByteArray(64 * 1024)
        var remaining = size
        while (true) {
            currentCoroutineContext().ensureActive()
            val n = input.read(chunk)
            if (n < 0) break
            remaining -= n
            check(remaining >= 0) { "설치 파일이 예상보다 큽니다." }
            hash.update(chunk, 0, n)
            out.write(chunk, 0, n)
        }
        check(remaining == 0L && hash.digest().joinToString("") { "%02x".format(it) } == digest) {
            "설치 파일의 크기 또는 SHA-256 값이 일치하지 않습니다."
        }
    }
}

// A mixed release feed can contain older Android builds after newer host releases.
internal fun latestAndroidRelease(pages: Sequence<JSONArray>): AndroidRelease {
    var newest: JSONObject? = null
    var highest = 0
    for (page in pages) for (release in page.objects()) {
        val tag = release.optString("tag_name")
        if (
            !tag.startsWith("android/v") ||
                release.optBoolean("draft") ||
                release.optBoolean("prerelease")
        )
            continue
        val code = androidVersionCode(tag.removePrefix("android/v")) ?: continue
        if (code > highest) {
            highest = code
            newest = release
        }
    }
    checkNotNull(newest) { "공개된 Android 정식 버전이 없습니다." }
    val asset =
        newest.getJSONArray("assets").objects().singleOrNull {
            it.optString("name") == apk && it.optString("state") == "uploaded"
        }
    val digest = asset?.optString("digest").orEmpty()
    check(
        asset != null &&
            asset.optLong("id") > 0 &&
            asset.optLong("size") in 1..(512L shl 20) &&
            digest.matches(Regex("sha256:[0-9a-f]{64}"))
    ) {
        "릴리스의 APK 또는 검증 정보를 확인할 수 없습니다."
    }
    return AndroidRelease(
        newest.getString("tag_name").removePrefix("android/v"),
        asset.getLong("id"),
        asset.getLong("size"),
        digest.removePrefix("sha256:"),
    )
}

// Never send a Mac URL, device session or other credentials to GitHub.
private val github =
    OkHttpClient.Builder()
        .followSslRedirects(false)
        .callTimeout(5, TimeUnit.MINUTES)
        .readTimeout(30, TimeUnit.SECONDS)
        .build()

private inline fun <T> fetch(path: String, accept: String, read: (InputStream) -> T): T {
    val request =
        Request.Builder()
            .url(releases + path)
            .header("Accept", accept)
            .header("User-Agent", "minicloud-android")
            .build()
    github.newCall(request).execute().use {
        check(it.code == 200) { "GitHub 요청에 실패했습니다 (${it.code}). 잠시 후 다시 시도하세요." }
        return read(it.body!!.byteStream())
    }
}

internal suspend fun checkAndroid() =
    withContext(Dispatchers.IO) {
        latestAndroidRelease(
            sequence {
                var page = 1
                do {
                    this@withContext.ensureActive()
                    val rows =
                        fetch("?per_page=100&page=${page++}", "application/vnd.github+json") {
                            val limit = 8 shl 20
                            val data = it.readBounded(limit + 1)
                            check(data.size <= limit) { "릴리스 목록이 너무 큽니다." }
                            JSONArray(data.toString(Charsets.UTF_8))
                        }
                    yield(rows)
                } while (rows.length() == 100)
            }
        )
    }

@Suppress("DEPRECATION")
internal suspend fun AndroidRelease.installer(context: Context): Intent =
    withContext(Dispatchers.IO) {
        val directory = File(context.cacheDir, "updates")
        directory.mkdirs()
        directory.listFiles()?.forEach { it.delete() }
        val file = File.createTempFile("minicloud-", ".apk", directory)
        try {
            fetch("/assets/$assetID", "application/octet-stream") { input ->
                file.outputStream().use { verifyAndCopy(input, it) }
            }
            val pm = context.packageManager
            val flags = PackageManager.GET_SIGNING_CERTIFICATES
            val current = pm.getPackageInfo(context.packageName, flags)
            val update = pm.getPackageArchiveInfo(file.path, flags)
            check(
                update != null &&
                    update.packageName == context.packageName &&
                    update.versionName == version &&
                    update.longVersionCode == code.toLong() &&
                    update.longVersionCode > current.longVersionCode
            ) {
                "설치 파일의 앱 ID 또는 버전이 올바르지 않습니다."
            }
            val signers = current.signingInfo?.apkContentsSigners?.toSet()
            check(
                !signers.isNullOrEmpty() &&
                    update.signingInfo?.apkContentsSigners?.toSet() == signers
            ) {
                "앱 서명이 다릅니다. 현재 앱과 같은 키로 서명된 배포판이 필요합니다."
            }
            val uri = FileProvider.getUriForFile(context, "${context.packageName}.updates", file)
            Intent(Intent.ACTION_VIEW)
                .setDataAndType(uri, "application/vnd.android.package-archive")
                .addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
        } catch (e: Exception) {
            file.delete()
            throw e
        }
    }
