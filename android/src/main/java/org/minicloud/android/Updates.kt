package org.minicloud.android

import android.content.Intent
import android.provider.Settings
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.*
import androidx.compose.foundation.layout.*
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.*
import androidx.core.net.toUri
import androidx.lifecycle.withResumed
import java.io.IOException
import kotlinx.coroutines.*
import org.json.JSONObject

// Owned by the workspace so dismissing Settings doesn't abandon queued updates.
internal class Updates(
    val activity: MainActivity,
    private val scope: CoroutineScope,
    val drive: Drive? = null,
) {
    @Suppress("DEPRECATION")
    private val installed = activity.packageManager.getPackageInfo(activity.packageName, 0)
    val current = installed.versionName.orEmpty()
    var latest by mutableStateOf<AndroidRelease?>(null)
    var appMessage by mutableStateOf("")
    var appBusy by mutableStateOf(false)
    var host by mutableStateOf<JSONObject?>(null)
    var hostMessage by mutableStateOf("")
    var hostBusy by mutableStateOf(false)
    var installing by mutableStateOf(false)
        private set

    private suspend fun drain() {
        // Stop admission before taking a snapshot. Transfers waiting for the serial writer
        // may not have reached the Mac's upload queue yet.
        installing = true
        drive?.transfers?.map { it.job }?.joinAll()
    }

    fun android(install: Boolean = false) {
        if (appBusy || installing || install && hostBusy) return
        val release = latest
        appBusy = true
        if (install) installing = true
        scope.launch {
            try {
                if (install && release != null) {
                    appMessage = "전송이 끝나면 다운로드합니다."
                    drain()
                    appMessage = "APK 다운로드 및 서명 확인 중…"
                    val intent = release.installer(activity)
                    activity.lifecycle.withResumed { activity.startActivity(intent) }
                    appMessage = "Android 설치 화면에서 업데이트를 확인하세요."
                } else {
                    latest = null
                    appMessage = "GitHub에서 확인 중…"
                    val result = checkAndroid()
                    if (
                        result.code > installed.longVersionCode &&
                            result.code > (androidVersionCode(current) ?: 0)
                    ) {
                        latest = result
                        appMessage = "새 버전 ${result.version}을 설치할 수 있습니다."
                    } else appMessage = "최신 버전을 사용 중입니다."
                }
            } catch (e: Exception) {
                ensureActive()
                appMessage =
                    when (e) {
                        is IOException -> "GitHub 연결과 기기 저장 공간을 확인하세요."
                        is IllegalStateException -> e.message ?: "설치 파일 검증에 실패했습니다."
                        else -> "앱 업데이트에 실패했습니다. 잠시 후 다시 시도하세요."
                    }
            } finally {
                if (install) installing = false
                appBusy = false
            }
        }
    }

    fun mac(action: String = "") {
        val client = drive?.api ?: return
        if (hostBusy || installing) return
        hostBusy = true
        scope.launch {
            try {
                if (action == "install") {
                    hostMessage = "기기에서 대기 중인 전송을 마치고 Mac에 업데이트를 요청합니다."
                    drain()
                    activity.restartVersion = host!!.getString("Latest")
                }
                hostMessage = "Mac에 연결 중…"
                var reply =
                    when (action) {
                        "install" ->
                            client.call(
                                "update/install",
                                json("Version" to activity.restartVersion),
                            )
                        "check" -> client.call("update/check", JSONObject())
                        else -> client.call("update")
                    }
                while (true) {
                    val info = reply.obj()
                    host = info
                    val status = info.getString("Status")
                    val current = info.getString("Current")
                    val expected = activity.restartVersion
                    hostMessage = info.optString("Message")
                    if (status !in setOf("checking", "waiting", "downloading", "installing")) {
                        if (expected != null && status != "failed") {
                            hostMessage =
                                if (current == expected) "업데이트 후 Mac에 다시 연결했습니다."
                                else "Mac이 $current 버전으로 실행 중입니다. Mac에서 업데이트 상태를 확인하세요."
                        }
                        activity.restartVersion = null
                        break
                    }
                    if (status != "checking") installing = true
                    delay(1500)
                    reply = client.call("update")
                }
            } catch (e: Exception) {
                ensureActive()
                if (e is Expired || e is IOException && activity.restartVersion != null) {
                    activity.sessionEnded(client)
                } else {
                    activity.restartVersion = null
                    hostMessage =
                        if (e.message == "404 page not found") "이 Mac은 원격 업데이트를 지원하지 않습니다."
                        else e.explain()
                }
            } finally {
                installing = false
                hostBusy = false
            }
        }
    }
}

@Composable
internal fun Updates.SettingsDialog(close: () -> Unit) {
    val pm = activity.packageManager
    val permission =
        rememberLauncherForActivityResult(ActivityResultContracts.StartActivityForResult()) {
            if (pm.canRequestPackageInstalls()) android(true)
            else appMessage = "설치 권한이 필요합니다. 업데이트를 눌러 다시 허용하세요."
        }
    LaunchedEffect(this) { mac() }

    AlertDialog(
        onDismissRequest = close,
        title = { Text("설정", fontWeight = FontWeight.Bold, fontSize = 21.sp) },
        text = {
            Column(
                Modifier.fillMaxWidth().verticalScroll(rememberScrollState()),
                verticalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                VersionSection(
                    "Android 앱",
                    current,
                    appMessage,
                    appBusy,
                    enabled = !installing && !hostBusy,
                    available = latest != null,
                    check = { android() },
                ) {
                    if (pm.canRequestPackageInstalls()) android(true)
                    else {
                        appMessage = "minicloud에 ‘이 출처 허용’을 켠 뒤 돌아오세요."
                        try {
                            permission.launch(
                                Intent(
                                    Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES,
                                    "package:${activity.packageName}".toUri(),
                                )
                            )
                        } catch (_: Exception) {
                            appMessage = "Android 설정에서 minicloud의 외부 앱 설치를 허용하세요."
                        }
                    }
                }
                if (drive != null) {
                    HorizontalDivider(color = Rule)
                    val info = host
                    val allowed = info?.optBoolean("CanUpdate") == true
                    VersionSection(
                        "Mac 호스트",
                        info?.optString("Current").orEmpty(),
                        hostMessage,
                        hostBusy,
                        enabled = !installing,
                        available = allowed && info?.optBoolean("Available") == true,
                        check = { mac(if (allowed) "check" else "") },
                        label = if (allowed) "업데이트 확인" else "상태 새로고침",
                    ) {
                        mac("install")
                    }
                    if (info != null && info.optBoolean("HasUpdateKey", true))
                        Text(
                            if (allowed) "업데이트하면 업로드가 끝난 후 Mac 서버가 재시작됩니다. 연결이 잠시 끊깁니다."
                            else "Mac의 ‘연결 기기’에서 이 기기의 업데이트를 허용한 뒤 새로고침하세요.",
                            color = Muted,
                            fontSize = 13.sp,
                            lineHeight = 19.sp,
                        )
                }
            }
        },
        confirmButton = { TextButton(close) { Text("닫기") } },
    )
}

@Composable
private fun VersionSection(
    title: String,
    version: String,
    message: String,
    busy: Boolean,
    enabled: Boolean,
    available: Boolean,
    check: () -> Unit,
    label: String = "업데이트 확인",
    install: () -> Unit,
) {
    Text("$title  $version", color = Ink, fontWeight = FontWeight.SemiBold, fontSize = 17.sp)
    if (message.isNotBlank()) Text(message, color = Muted, fontSize = 14.sp, lineHeight = 21.sp)
    if (busy) LinearProgressIndicator(Modifier.fillMaxWidth())
    else
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            OutlinedButton(check, enabled = enabled) { Text(label) }
            if (available) Button(install, enabled = enabled) { Text("업데이트") }
        }
}
