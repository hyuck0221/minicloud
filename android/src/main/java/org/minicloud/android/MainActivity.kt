package org.minicloud.android

import android.app.KeyguardManager
import android.content.Context
import android.os.Bundle
import android.security.keystore.*
import androidx.activity.ComponentActivity
import androidx.activity.compose.*
import androidx.compose.foundation.*
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.HelpOutline
import androidx.compose.material.icons.outlined.*
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.*
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.*
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.drawscope.scale
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.*
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.*
import androidx.lifecycle.*
import java.security.KeyStore
import kotlinx.coroutines.*

val Blue = Color(0xff1760ee)
val Ink = Color(0xff191c22)
val Muted = Color(0xff676e79)
val Mist = Color(0xfff4f5f7)
val Pale = Color(0xffeaf2ff)
val Red = Color(0xffcd3341)
val Rule = Color(0xffe8eaee)
val Green = Color(0xff007858)

fun Exception.explain() =
    when (this) {
        is java.io.IOException -> "Mac과 연결할 수 없습니다. 네트워크와 서버 상태를 확인하세요."
        is java.security.GeneralSecurityException -> "기기의 잠금 설정과 등록 키를 확인하세요."
        else -> message ?: "처리하지 못했습니다. 다시 시도하세요."
    }

class MainActivity : ComponentActivity() {
    val prefs by lazy { getSharedPreferences("host", Context.MODE_PRIVATE) }
    var client by mutableStateOf<Client?>(null)
    var error by mutableStateOf("")
    var code by mutableStateOf("")
    var connecting by mutableStateOf(false)
    var address by mutableStateOf("")
    private var attempt: Job? = null
    var restartVersion: String? = null
    private val approvalMessage = "이전 연결이 종료되었습니다. 다시 연결을 요청하고 Mac에서 확인 번호를 승인하세요."

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        address = prefs.getString("origin", "").orEmpty()
        setContent {
            MaterialTheme(
                colorScheme =
                    lightColorScheme(
                        primary = Blue,
                        onSurface = Ink,
                        onBackground = Ink,
                        background = Color.White,
                        onSurfaceVariant = Muted,
                        surfaceVariant = Mist,
                        surfaceContainer = Mist,
                        surfaceTint = Color.Transparent,
                        outline = Color(0xff969da7),
                        outlineVariant = Rule,
                        secondary = Blue,
                        secondaryContainer = Pale,
                        onSecondaryContainer = Blue,
                        onPrimaryContainer = Blue,
                        surface = Color.White,
                        primaryContainer = Pale,
                        error = Red,
                    )
            ) {
                Surface(Modifier.fillMaxSize(), color = Color.White) {
                    Box(Modifier.fillMaxSize().windowInsetsPadding(WindowInsets.safeDrawing)) {
                        val current = client
                        if (current == null) Setup()
                        else key(current) { Workspace(this@MainActivity, current) }
                    }
                }
            }
        }
        if (address.isNotEmpty() && origin() == null) {
            address = ""
            error = "Mac에서 WebRTC를 켜고 외부 주소를 복사해 다시 등록하세요."
        } else if (prefs.getBoolean("manual:$address", false)) error = approvalMessage
        else if (prefs.contains("host:$address")) connect(true, false)
    }

    fun sessionEnded(source: Client) {
        if (client !== source) return
        val target = restartVersion
        if (target != null && prefs.contains("host:${source.origin}")) {
            disconnect()
            restartVersion = target
            connect(true, false)
            return
        }
        requireManualConnection(source.origin)
        disconnect(approvalMessage)
    }

    private fun requireManualConnection(host: String) {
        if (prefs.contains("host:$host")) prefs.edit().putBoolean("manual:$host", true).apply()
    }

    fun disconnect(message: String = "") {
        attempt?.cancel()
        restartVersion = null
        connecting = false
        code = ""
        client?.close()
        client = null
        error = message
    }

    override fun onDestroy() {
        disconnect()
        super.onDestroy()
    }

    fun origin(): String? = address.trim().takeIf { webRTCLink.matches(it) }

    fun connect(remember: Boolean, qr: Boolean) {
        val host =
            origin()
                ?: run {
                    error = "Mac에서 복사한 WebRTC 외부 주소 전체를 입력하세요."
                    return
                }
        address = host
        val next = Client(host, prefs)
        error = ""
        connecting = true
        attempt =
            lifecycleScope.launch {
                try {
                    val known = prefs.contains("host:$host")
                    val approval = if (known) prefs.getBoolean("qr:$host", false) else qr
                    val requestApproval = prefs.getBoolean("manual:$host", false)
                    // A restarted host has no active sessions. Reconnect only with the
                    // remembered identity and pinned key. Never retry a denied registration.
                    var retries = if (restartVersion == null) 0 else 3
                    while (true) {
                        try {
                            if (restartVersion != null) delay(5000)
                            next.connect(
                                this@MainActivity,
                                known || remember || approval,
                                approval,
                                requestApproval,
                            ) {
                                code = it
                            }
                            break
                        } catch (e: java.io.IOException) {
                            if (e is RegistrationDenied || retries-- == 0) throw e
                        }
                    }
                    prefs.edit().remove("manual:$host").apply()
                    client = next
                } catch (e: RegistrationDenied) {
                    ensureActive()
                    requireManualConnection(host)
                    error = approvalMessage
                } catch (e: Exception) {
                    ensureActive()
                    error = e.explain()
                } finally {
                    if (client !== next) next.close()
                    if (isActive) {
                        if (client !== next) restartVersion = null
                        connecting = false
                        code = ""
                    }
                }
            }
    }

    @Composable
    fun Setup() {
        val secure = getSystemService(KeyguardManager::class.java).isDeviceSecure
        var qr by remember { mutableStateOf(secure) }
        var persist by remember { mutableStateOf(true) }
        var reset by remember { mutableStateOf(false) }
        var help by remember { mutableStateOf(false) }
        var settings by remember { mutableStateOf(false) }
        val scope = rememberCoroutineScope()
        val updates = remember { Updates(this, scope) }
        val host = origin()
        val known = host != null && prefs.contains("host:$host")
        val focus = LocalFocusManager.current
        val submit = {
            if (!connecting && !updates.installing && address.isNotBlank()) {
                focus.clearFocus()
                connect(persist, qr)
            }
        }
        BackHandler(connecting) { disconnect() }

        SetupLayout(
            onHelp = { help = true },
            onSettings = if (connecting) null else ({ settings = true }),
            fields = {
                if (connecting) {
                    val waiting = code.isNotEmpty()
                    Text(
                        when {
                            waiting -> "Mac에서 승인해 주세요"
                            restartVersion != null -> "업데이트 후 Mac에 다시 연결 중"
                            else -> "WebRTC로 연결 중"
                        },
                        fontSize = 27.sp,
                        lineHeight = 36.sp,
                        fontWeight = FontWeight.Bold,
                    )
                    Text(
                        address,
                        Modifier.padding(top = 8.dp),
                        color = Muted,
                        fontSize = 15.sp,
                        maxLines = 2,
                        overflow = TextOverflow.Ellipsis,
                    )
                    if (waiting) {
                        Text(
                            code,
                            Modifier.fillMaxWidth().padding(vertical = 24.dp).semantics {
                                liveRegion = LiveRegionMode.Polite
                            },
                            fontSize = 38.sp,
                            lineHeight = 46.sp,
                            letterSpacing = 4.sp,
                            color = Blue,
                            fontWeight = FontWeight.Bold,
                        )
                        Text(
                            "Mac의 ‘연결 기기’에서 확인 번호와 요청 권한을 확인하고 2분 안에 승인해 주세요.",
                            fontSize = 15.sp,
                            lineHeight = 23.sp,
                            color = Muted,
                        )
                    } else LinearProgressIndicator(Modifier.fillMaxWidth().padding(top = 24.dp))
                } else {
                    Text(
                        "내 Mac에 연결",
                        fontSize = 28.sp,
                        lineHeight = 36.sp,
                        fontWeight = FontWeight.Bold,
                        letterSpacing = (-.5).sp,
                    )
                    Text(
                        "Mac에서 복사한 WebRTC 외부 주소를 붙여 넣으세요.",
                        Modifier.padding(top = 8.dp, bottom = 24.dp),
                        fontSize = 15.sp,
                        lineHeight = 23.sp,
                        color = Muted,
                    )
                    OutlinedTextField(
                        value = address,
                        onValueChange = {
                            address = it
                            error = ""
                        },
                        modifier = Modifier.fillMaxWidth(),
                        label = { Text("서버 주소") },
                        placeholder = { Text("https://minicloud.hshim.dev/#rtc=…") },
                        trailingIcon =
                            if (address.isEmpty()) null
                            else {
                                {
                                    IconButton({
                                        address = ""
                                        error = ""
                                    }) {
                                        Icon(Icons.Outlined.Close, "주소 지우기", tint = Muted)
                                    }
                                }
                            },
                        singleLine = true,
                        keyboardOptions =
                            KeyboardOptions(
                                keyboardType = KeyboardType.Uri,
                                imeAction = ImeAction.Done,
                                autoCorrectEnabled = false,
                            ),
                        keyboardActions = KeyboardActions(onDone = { submit() }),
                        shape = RoundedCornerShape(12.dp),
                        colors =
                            OutlinedTextFieldDefaults.colors(
                                unfocusedBorderColor = Muted.copy(alpha = .5f),
                                unfocusedLabelColor = Muted,
                            ),
                        isError = address.isNotBlank() && host == null && error.isNotEmpty(),
                    )
                    if (error.isNotEmpty()) {
                        Text(
                            error,
                            Modifier.padding(top = 12.dp).semantics {
                                liveRegion = LiveRegionMode.Polite
                            },
                            color = Red,
                            fontSize = 14.sp,
                            lineHeight = 21.sp,
                        )
                    }
                    if (!known) {
                        Spacer(Modifier.height(16.dp))
                        if (secure) {
                            Toggle("브라우저 QR 승인", qr) { qr = it }
                            Text(
                                "기기 잠금으로 다른 브라우저의 연결을 승인합니다.",
                                fontSize = 14.sp,
                                lineHeight = 21.sp,
                                color = Muted,
                            )
                        } else
                            Text(
                                "브라우저 QR 승인을 사용하려면 화면 잠금을 설정하세요.",
                                fontSize = 14.sp,
                                lineHeight = 21.sp,
                                color = Muted,
                            )
                        if (!qr) Toggle("이 기기 기억하기", persist) { persist = it }
                    }
                }
            },
            actions = {
                if (connecting) {
                    OutlinedButton(
                        { disconnect() },
                        Modifier.fillMaxWidth().heightIn(min = 54.dp),
                        shape = RoundedCornerShape(12.dp),
                    ) {
                        Text("취소", fontSize = 16.sp)
                    }
                } else {
                    Button(
                        onClick = submit,
                        enabled = address.isNotBlank() && !updates.installing,
                        modifier = Modifier.fillMaxWidth().heightIn(min = 54.dp),
                        shape = RoundedCornerShape(12.dp),
                    ) {
                        Text(
                            when {
                                !known -> "연결 요청"
                                prefs.getBoolean("manual:$host", false) -> "다시 연결 요청"
                                else -> "다시 연결"
                            },
                            fontSize = 16.sp,
                            fontWeight = FontWeight.SemiBold,
                        )
                    }
                    if (known)
                        TextButton({ reset = true }, Modifier.align(Alignment.CenterHorizontally)) {
                            Text("이 기기의 등록 초기화", color = Muted)
                        }
                }
            },
        )
        if (settings) updates.SettingsDialog { settings = false }
        if (help)
            AlertDialog(
                onDismissRequest = { help = false },
                title = { Text("Mac 연결 도움말", fontWeight = FontWeight.Bold, fontSize = 21.sp) },
                text = {
                    Column(
                        Modifier.verticalScroll(rememberScrollState()),
                        verticalArrangement = Arrangement.spacedBy(14.dp),
                    ) {
                        Text("Mac에서 설정 → 설정 변경 → WebRTC 외부 접속을 켜고 저장한 뒤 서버를 재시작하세요.")
                        Text("홈에서 ‘외부 주소 복사’를 누르고 #rtc= 부분을 포함한 전체 주소를 붙여 넣으세요.")
                        Text("처음 연결할 때는 Mac의 ‘연결 기기’에서 번호가 일치하는지 확인한 뒤 승인하세요.")
                    }
                },
                containerColor = Color.White,
                shape = RoundedCornerShape(20.dp),
                confirmButton = { TextButton({ help = false }) { Text("확인") } },
            )
        if (reset)
            Confirm(
                "등록을 초기화할까요?",
                "Mac에서도 이전 등록을 해제하세요. 다시 연결할 때 새 확인 번호가 필요합니다.",
                { reset = false },
            ) {
                reset = false
                runCatching {
                        val store = KeyStore.getInstance("AndroidKeyStore").apply { load(null) }
                        for (key in listOf("identity", "approval")) store.deleteEntry(
                            "minicloud.$key.$host"
                        )
                        prefs
                            .edit()
                            .remove("host:$host")
                            .remove("qr:$host")
                            .remove("manual:$host")
                            .remove("origin")
                            .apply()
                        address = ""
                        error = ""
                    }
                    .onFailure { error = "등록 키를 삭제하지 못했습니다." }
            }
    }
}

@Composable
private fun SetupLayout(
    onHelp: () -> Unit,
    onSettings: (() -> Unit)?,
    fields: @Composable ColumnScope.() -> Unit,
    actions: @Composable ColumnScope.() -> Unit,
) {
    BoxWithConstraints(
        Modifier.fillMaxSize().background(Color.White),
        contentAlignment = Alignment.Center,
    ) {
        val wide = maxWidth >= 760.dp
        val showArt = maxHeight >= 600.dp || wide
        val gutter = if (wide) 40.dp else 24.dp
        Column(
            Modifier.widthIn(max = if (wide) 1040.dp else 508.dp)
                .fillMaxSize()
                .padding(horizontal = gutter)
        ) {
            Row(
                Modifier.fillMaxWidth().height(64.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Image(
                    painterResource(R.drawable.cloud),
                    null,
                    Modifier.size(30.dp).clip(RoundedCornerShape(8.dp)),
                )
                Text(
                    "minicloud",
                    Modifier.weight(1f).padding(start = 9.dp),
                    fontWeight = FontWeight.Bold,
                    fontSize = 20.sp,
                    letterSpacing = (-.6).sp,
                )
                if (onSettings != null) Tool(Icons.Outlined.Settings, "설정", Muted, onSettings)
                IconButton(onHelp, modifier = Modifier.offset(x = 10.dp)) {
                    Icon(Icons.AutoMirrored.Outlined.HelpOutline, "연결 도움말", tint = Muted)
                }
            }
            Row(
                Modifier.weight(1f).fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                if (wide) {
                    Box(
                        Modifier.weight(1f).padding(end = 48.dp),
                        contentAlignment = Alignment.Center,
                    ) {
                        DevicesArtwork(Modifier)
                    }
                }
                BoxWithConstraints(Modifier.weight(1f).fillMaxHeight()) {
                    val height = maxHeight
                    // Keep the primary action close to the thumb while allowing small windows
                    // and large accessibility fonts to scroll through the entire form.
                    Column(
                        Modifier.fillMaxWidth()
                            .verticalScroll(rememberScrollState())
                            .heightIn(min = height),
                        verticalArrangement = if (wide) Arrangement.Center else Arrangement.Top,
                    ) {
                        if (showArt && !wide) {
                            DevicesArtwork(
                                Modifier.align(Alignment.CenterHorizontally)
                                    .padding(vertical = 16.dp)
                                    .width((height * .32f).coerceIn(160.dp, 240.dp))
                            )
                        } else Spacer(Modifier.height(12.dp))
                        fields()
                        if (!wide) Spacer(Modifier.weight(1f))
                        Spacer(Modifier.height(28.dp))
                        actions()
                        Spacer(Modifier.height(20.dp))
                    }
                }
            }
        }
    }
}

@Composable
fun Toggle(label: String, value: Boolean, change: (Boolean) -> Unit) {
    Row(
        Modifier.fillMaxWidth()
            .heightIn(min = 52.dp)
            .toggleable(value, role = Role.Switch, onValueChange = change),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(label, Modifier.weight(1f), fontWeight = FontWeight.Medium, fontSize = 16.sp)
        Switch(
            value,
            null,
            colors =
                SwitchDefaults.colors(
                    uncheckedBorderColor = Color.Transparent,
                    uncheckedTrackColor = Color(0xffdae0e7),
                    uncheckedThumbColor = Color.White,
                ),
        )
    }
}

@Composable
fun Confirm(title: String, body: String, close: () -> Unit, accept: () -> Unit) {
    AlertDialog(
        onDismissRequest = close,
        containerColor = Color.White,
        shape = RoundedCornerShape(20.dp),
        title = { Text(title, fontSize = 21.sp, fontWeight = FontWeight.Bold) },
        text = { Text(body) },
        dismissButton = { TextButton(close) { Text("취소") } },
        confirmButton = { TextButton(accept) { Text("확인", color = Red) } },
    )
}

// Pairing artwork uses a shared viewport across phone and tablet layouts.
@Composable
private fun DevicesArtwork(modifier: Modifier) {
    Canvas(modifier.widthIn(max = 360.dp).aspectRatio(252f / 170f)) {
        scale(size.width / 252f, pivot = Offset.Zero) {
            fun panel(x: Float, y: Float, w: Float, h: Float, r: Float, color: Color) {
                drawRoundRect(color, Offset(x, y), Size(w, h), CornerRadius(r))
            }
            val edge = Color(0xffc1cdde)
            val glass = Color(0xffe5eeff)
            val shell = Color(0xff354b70)
            drawOval(Color(0xffeef2f8), Offset(6f, 143f), Size(240f, 16f))
            // Monitor and brushed stand
            panel(98f, 116f, 44f, 29f, 4f, edge)
            panel(83f, 141f, 74f, 6f, 3f, edge)
            panel(23f, 16f, 194f, 115f, 11f, shell)
            panel(29f, 22f, 182f, 103f, 6f, glass)
            // Connected cloud
            drawCircle(Blue, 17f, Offset(94f, 81f))
            drawCircle(Blue, 25f, Offset(118f, 70f))
            drawCircle(Blue, 18f, Offset(144f, 80f))
            panel(94f, 78f, 50f, 20f, 0f, Blue)
            drawLine(
                Color.White,
                Offset(109f, 75f),
                Offset(116f, 82f),
                4f,
                androidx.compose.ui.graphics.StrokeCap.Round,
            )
            drawLine(
                Color.White,
                Offset(116f, 82f),
                Offset(131f, 66f),
                4f,
                androidx.compose.ui.graphics.StrokeCap.Round,
            )
            // Companion phone
            panel(174f, 60f, 55f, 91f, 9f, shell)
            panel(178f, 64f, 47f, 83f, 6f, Color.White)
            panel(193f, 65f, 17f, 3f, 1.5f, shell)
            panel(193f, 141f, 17f, 2f, 1f, edge)
            repeat(3) { i ->
                val top = 81f + i * 18f
                panel(184f, top, 9f, 10f, 2f, if (i == 0) Blue else Color(0xff8eb4ff))
                panel(197f, top + 1f, 21f, 3f, 1.5f, edge)
                panel(197f, top + 6f, 15f, 2f, 1f, glass)
            }
            // Folder and inset document
            panel(8f, 99f, 33f, 19f, 5f, Blue)
            panel(8f, 105f, 70f, 45f, 5f, Blue)
            panel(15f, 110f, 57f, 30f, 2f, Color.White)
            val folder =
                Path().apply {
                    moveTo(9f, 145f)
                    lineTo(15f, 119f)
                    quadraticTo(16f, 116f, 20f, 116f)
                    lineTo(80f, 116f)
                    quadraticTo(85f, 116f, 84f, 121f)
                    lineTo(78f, 146f)
                    quadraticTo(77f, 150f, 72f, 150f)
                    lineTo(13f, 150f)
                    quadraticTo(8f, 150f, 9f, 145f)
                    close()
                }
            drawPath(folder, Color(0xff6b9eff))
        }
    }
}
