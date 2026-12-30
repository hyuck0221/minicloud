package org.minicloud.android

import android.media.MediaDataSource
import android.media.MediaPlayer
import android.view.SurfaceHolder
import android.view.SurfaceView
import androidx.compose.foundation.*
import androidx.compose.foundation.gestures.rememberTransformableState
import androidx.compose.foundation.gestures.transformable
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.DriveFileMove
import androidx.compose.material.icons.filled.Star
import androidx.compose.material.icons.outlined.*
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.*
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.*
import androidx.compose.ui.viewinterop.AndroidView
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LifecycleEventEffect
import java.io.IOException
import kotlinx.coroutines.*
import org.json.*

fun Drive.encrypt(f: FileItem, enabled: Boolean) = mutate {
    val updated = api.call("encryption", f.ref.put("Encrypted", enabled)).obj()
    preserve(f, updated.getString("Version"))
}

private val images =
    setOf("jpg", "jpeg", "png", "gif", "webp", "bmp", "heic", "avif", "tif", "tiff")
private val videos = setOf("mp4", "mov", "webm", "avi", "m4v", "mkv")
private val songs = setOf("mp3", "m4a", "wav", "ogg", "flac", "aac")
private val texts = setOf("txt", "md", "csv", "json", "log")

@Composable
fun Drive.Details(f: FileItem, modifier: Modifier) {
    var annotation by remember(f) { mutableStateOf<JSONObject?>(null) }
    var text by remember(f) { mutableStateOf<String?>(null) }
    var loaded by remember(f) { mutableStateOf(false) }
    var editor by remember(f) { mutableStateOf<String?>(null) }
    val favorite = f.id in stars
    val editableText = f.extension in texts && f.size <= 1048576
    LaunchedEffect(f) {
        try {
            annotation = api.call(f.url("annotations")).obj()
        } catch (e: Exception) {
            report(e)
        }
        if (editableText)
            try {
                text =
                    api.call(f.url("preview"))
                        .data
                        .decodeToString(throwOnInvalidSequence = true)
                        .takeUnless { it.contains('\u0000') }
            } catch (e: Exception) {
                if (e is Expired || e is CancellationException) report(e)
            }
        loaded = true
    }
    editor?.let { EditFile(f, annotation, text, it) { editor = null } }
    Column(modifier.fillMaxHeight().background(Color.White)) {
        Row(
            Modifier.fillMaxWidth().heightIn(min = 56.dp).padding(horizontal = 4.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Tool(Icons.Outlined.Close, "상세 닫기", Ink) { detail = null }
            Text(
                f.name,
                Modifier.weight(1f).padding(horizontal = 6.dp),
                fontSize = 17.sp,
                fontWeight = FontWeight.SemiBold,
                maxLines = 2,
                overflow = TextOverflow.Ellipsis,
                color = Ink,
            )
            Tool(Icons.Outlined.MoreVert, "파일 작업", Ink) { actionsFor(f) }
        }
        HorizontalDivider(color = Rule)
        Column(
            Modifier.fillMaxWidth().verticalScroll(rememberScrollState()).padding(bottom = 24.dp)
        ) {
            Box(Modifier.fillMaxWidth().background(Mist), contentAlignment = Alignment.Center) {
                when {
                    editableText && !loaded -> PreviewLoading()
                    text != null -> TextDocument(f, text!!)
                    f.extension in images -> Photo(f)
                    f.extension in videos || f.extension in songs ->
                        Player(f, f.extension in videos)
                    else -> DocumentSymbol(f, if (editableText) "텍스트를 미리 볼 수 없습니다." else "")
                }
            }
            Row(Modifier.fillMaxWidth().padding(horizontal = 6.dp)) {
                QuickAction(Icons.Outlined.Download, "다운로드") {
                    download(listOf(f))
                    dialog = "전송"
                }
                QuickAction(Icons.Outlined.Edit, "편집", enabled = loaded && !busy) { editor = "" }
                QuickAction(Icons.AutoMirrored.Outlined.DriveFileMove, "이동") { actionsFor(f, "이동") }
                QuickAction(
                    if (favorite) Icons.Filled.Star else Icons.Outlined.StarBorder,
                    "즐겨찾기",
                    active = favorite,
                ) {
                    toggle(f)
                }
            }
            HorizontalDivider(color = Rule)
            Column(
                Modifier.widthIn(max = 680.dp)
                    .align(Alignment.CenterHorizontally)
                    .padding(horizontal = 20.dp)
            ) {
                Text(
                    "파일 정보",
                    Modifier.padding(top = 20.dp, bottom = 8.dp),
                    color = Ink,
                    fontWeight = FontWeight.SemiBold,
                    fontSize = 16.sp,
                )
                Attribute("위치", action = { navigate(Location(path = f.parent)) }) {
                    Text(
                        if (f.parent.isEmpty()) "내 파일"
                        else "내 파일 / " + f.parent.replace("/", " / "),
                        Modifier.weight(1f),
                        color = Blue,
                        fontSize = 15.sp,
                    )
                }
                Attribute("크기") { Text(size(f.size), color = Ink, fontSize = 15.sp) }
                Attribute("수정일") { Text(f.date, color = Ink, fontSize = 15.sp) }
                f.encrypted?.let { encrypted ->
                    Toggle("호스트 암호화", encrypted) { enabled ->
                        if (enabled) encrypt(f, true) else dialog = "암호화 해제"
                    }
                }
                HorizontalDivider(Modifier.padding(vertical = 8.dp), color = Rule)
                val tags =
                    annotation
                        ?.optJSONArray("tags")
                        ?.let { a -> List(a.length()) { a.getString(it) }.joinToString(", ") }
                        .orEmpty()
                val memo = annotation?.optString("memo").orEmpty()
                val editable = loaded && annotation != null && !busy
                Attribute("카테고리", action = if (editable) ({ editor = "카테고리" }) else null) {
                    Text(
                        tags.ifBlank { if (editable) "카테고리 추가" else "—" },
                        Modifier.weight(1f),
                        color = if (tags.isBlank()) Muted else Ink,
                        fontSize = 15.sp,
                    )
                }
                Attribute("메모", action = if (editable) ({ editor = "메모" }) else null) {
                    Text(
                        memo.ifBlank { if (editable) "메모 추가" else "—" },
                        Modifier.weight(1f),
                        color = if (memo.isBlank()) Muted else Ink,
                        fontSize = 15.sp,
                    )
                }
            }
        }
    }
}

@Composable
private fun RowScope.QuickAction(
    icon: ImageVector,
    label: String,
    enabled: Boolean = true,
    active: Boolean = false,
    action: () -> Unit,
) {
    Column(
        Modifier.weight(1f)
            .clickable(enabled = enabled, role = Role.Button, onClick = action)
            .padding(vertical = 14.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(5.dp),
    ) {
        Icon(
            icon,
            if (active) "즐겨찾기 해제" else null,
            Modifier.size(23.dp),
            tint =
                when {
                    !enabled -> Muted.copy(alpha = .5f)
                    active -> Color(0xffe6a316)
                    else -> Ink
                },
        )
        Text(
            label,
            color = if (enabled) Ink else Muted,
            fontSize = 12.sp,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
        )
    }
}

@Composable
private fun Attribute(
    label: String,
    action: (() -> Unit)? = null,
    content: @Composable RowScope.() -> Unit,
) {
    val interaction =
        if (action != null) Modifier.clickable(role = Role.Button, onClick = action) else Modifier
    Row(
        Modifier.fillMaxWidth()
            .then(interaction)
            .heightIn(min = if (action != null) 48.dp else 38.dp)
            .padding(vertical = 6.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(label, Modifier.width(86.dp), color = Muted, fontSize = 14.sp)
        content()
        if (action != null)
            Icon(Icons.Outlined.ChevronRight, null, Modifier.size(19.dp), tint = Muted)
    }
}

@Composable
private fun DocumentSymbol(f: FileItem, error: String = "") {
    Column(
        Modifier.fillMaxWidth().padding(vertical = 38.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        FileArtwork(f, Modifier.size(80.dp))
        if (error.isNotEmpty())
            Text(error, Modifier.padding(top = 12.dp), color = Muted, fontSize = 14.sp)
    }
}

@Composable
private fun PreviewLoading() {
    Box(Modifier.fillMaxWidth().height(160.dp), contentAlignment = Alignment.Center) {
        CircularProgressIndicator(Modifier.size(24.dp), strokeWidth = 2.dp)
    }
}

@Composable
private fun FullPreview(f: FileItem, close: () -> Unit, content: @Composable () -> Unit) {
    Dialog(
        onDismissRequest = close,
        properties = DialogProperties(usePlatformDefaultWidth = false),
    ) {
        Column(Modifier.fillMaxSize().background(Color.White)) {
            Row(
                Modifier.fillMaxWidth().padding(4.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Tool(Icons.Outlined.Close, "미리보기 닫기", Ink, close)
                Line(f.name, Modifier.weight(1f).padding(horizontal = 8.dp), bold = true)
            }
            HorizontalDivider(color = Rule)
            content()
        }
    }
}

@Composable
private fun TextDocument(f: FileItem, text: String) {
    var expanded by remember(f) { mutableStateOf(false) }
    if (expanded)
        FullPreview(f, { expanded = false }) {
            Column(Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(20.dp)) {
                SelectionContainer { Text(text, fontSize = 16.sp, lineHeight = 25.sp, color = Ink) }
            }
        }
    Box(
        Modifier.fillMaxWidth().heightIn(min = 142.dp).clickable(
            enabled = text.isNotEmpty(),
            onClickLabel = "전체 내용 보기",
        ) {
            expanded = true
        }
    ) {
        Text(
            text.take(1400).ifEmpty { "빈 문서" },
            Modifier.padding(start = 20.dp, top = 20.dp, bottom = 24.dp, end = 46.dp),
            fontSize = 14.sp,
            lineHeight = 22.sp,
            maxLines = 8,
            overflow = TextOverflow.Ellipsis,
            color = if (text.isEmpty()) Muted else Ink,
        )
        if (text.isNotEmpty())
            Icon(
                Icons.Outlined.OpenInFull,
                "전체 내용 보기",
                Modifier.align(Alignment.TopEnd).padding(14.dp).size(18.dp),
                tint = Muted,
            )
    }
}

private fun Drive.decodePhoto(f: FileItem): ImageBitmap {
    val bytes = api.exchange(f.url("preview"), limit = 32 * 1024 * 1024).data
    return decodeImage(bytes, 2048).asImageBitmap()
}

@Composable
private fun Drive.Photo(f: FileItem) {
    var image by remember(f) { mutableStateOf<ImageBitmap?>(null) }
    var failed by remember(f) { mutableStateOf(false) }
    var expanded by remember(f) { mutableStateOf(false) }
    LaunchedEffect(f) {
        try {
            image = withContext(Dispatchers.IO) { decodePhoto(f) }
        } catch (e: Exception) {
            if (e is Expired || e is CancellationException) report(e)
            failed = true
        }
    }
    val bitmap = image
    when {
        failed -> DocumentSymbol(f, "이미지를 미리 볼 수 없습니다.")
        bitmap == null -> PreviewLoading()
        else -> {
            BoxWithConstraints(
                Modifier.fillMaxWidth().clickable(onClickLabel = "이미지 크게 보기") { expanded = true }
            ) {
                val height =
                    (maxWidth * (bitmap.height.toFloat() / bitmap.width)).coerceIn(164.dp, 332.dp)
                val width = minOf(maxWidth, height * (bitmap.width.toFloat() / bitmap.height))
                Box(Modifier.align(Alignment.Center).width(width).height(height)) {
                    Image(bitmap, f.name, Modifier.fillMaxSize(), contentScale = ContentScale.Fit)
                    Icon(
                        Icons.Outlined.Fullscreen,
                        null,
                        Modifier.align(Alignment.BottomEnd)
                            .padding(12.dp)
                            .background(
                                Color.Black.copy(alpha = .38f),
                                androidx.compose.foundation.shape.CircleShape,
                            )
                            .padding(6.dp)
                            .size(20.dp),
                        tint = Color.White,
                    )
                }
            }
            if (expanded)
                FullPreview(f, { expanded = false }) {
                    var scale by remember { mutableFloatStateOf(1f) }
                    var offset by remember { mutableStateOf(Offset.Zero) }
                    BoxWithConstraints(
                        Modifier.fillMaxSize().clipToBounds().background(Color.Black)
                    ) {
                        val width = constraints.maxWidth.toFloat()
                        val height = constraints.maxHeight.toFloat()
                        val fit = minOf(width / bitmap.width, height / bitmap.height)
                        val zoom = rememberTransformableState { factor, pan, _ ->
                            scale = (scale * factor).coerceIn(1f, 5f)
                            val maxX = ((bitmap.width * fit * scale - width) / 2).coerceAtLeast(0f)
                            val maxY =
                                ((bitmap.height * fit * scale - height) / 2).coerceAtLeast(0f)
                            val next = offset + pan
                            offset =
                                Offset(next.x.coerceIn(-maxX, maxX), next.y.coerceIn(-maxY, maxY))
                        }
                        Image(
                            bitmap,
                            f.name,
                            Modifier.fillMaxSize()
                                .graphicsLayer {
                                    scaleX = scale
                                    scaleY = scale
                                    translationX = offset.x
                                    translationY = offset.y
                                }
                                .transformable(zoom),
                        )
                    }
                }
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun Drive.EditFile(
    f: FileItem,
    annotation: JSONObject?,
    text: String?,
    initialField: String,
    close: () -> Unit,
) {
    var name by remember { mutableStateOf(f.name) }
    var content by remember(text) { mutableStateOf(text.orEmpty()) }
    val original =
        annotation
            ?.optJSONArray("tags")
            ?.let { a -> List(a.length()) { a.getString(it) }.joinToString(", ") }
            .orEmpty()
    var tags by remember(original) { mutableStateOf(original) }
    var memo by remember(annotation) { mutableStateOf(annotation?.optString("memo").orEmpty()) }
    var problem by remember { mutableStateOf("") }
    var discard by remember { mutableStateOf(false) }
    val notesChanged =
        annotation != null && (tags != original || memo != annotation.optString("memo"))
    val textChanged = text != null && text != content
    val changed = notesChanged || textChanged || name != f.name
    if (discard) Confirm("수정을 취소할까요?", "저장하지 않은 내용이 사라집니다.", { discard = false }, close)
    val canDismiss by rememberUpdatedState(!changed && !busy)
    ModalBottomSheet(
        containerColor = Color.White,
        onDismissRequest = {
            if (!busy) {
                if (changed) discard = true else close()
            }
        },
        sheetState =
            rememberModalBottomSheetState(
                skipPartiallyExpanded = true,
                confirmValueChange = { value ->
                    if (value == SheetValue.Hidden && !canDismiss) {
                        if (!busy) discard = true
                        false
                    } else true
                },
            ),
    ) {
        Column(Modifier.fillMaxWidth()) {
            Row(
                Modifier.padding(start = 4.dp, end = 10.dp, bottom = 6.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                IconButton(
                    onClick = { if (changed) discard = true else close() },
                    enabled = !busy,
                ) {
                    Icon(Icons.Outlined.Close, "편집 닫기")
                }
                Line("파일 편집", Modifier.weight(1f).padding(horizontal = 6.dp), true, size = 18)
                TextButton(
                    {
                        mutate {
                            try {
                                if (notesChanged) {
                                    val next =
                                        json(
                                            "tags" to
                                                tags
                                                    .split(',', '，')
                                                    .map { it.trim() }
                                                    .filter { it.isNotEmpty() }
                                                    .distinct(),
                                            "memo" to memo,
                                            "revision" to annotation!!.getString("revision"),
                                        )
                                    val saved = api.call(f.url("annotations"), next).obj()
                                    annotation.put("revision", saved.getString("revision"))
                                }
                                if (name != f.name || textChanged) {
                                    val op =
                                        json(
                                            "files" to listOf(f.ref),
                                            "action" to if (textChanged) "edit" else "rename",
                                            "name" to name,
                                            "text" to if (textChanged) content else null,
                                        )
                                    api.call("change", op).headers["X-File-Version"]?.let {
                                        preserve(f, it)
                                    }
                                }
                                close()
                            } catch (e: Exception) {
                                problem = e.explain()
                                throw e
                            }
                        }
                    },
                    enabled = changed && !busy && name.isNotBlank(),
                ) {
                    Text("저장", fontSize = 16.sp, fontWeight = FontWeight.SemiBold)
                }
            }
            if (busy) LinearProgressIndicator(Modifier.fillMaxWidth())
            else HorizontalDivider(color = Rule)
            if (problem.isNotEmpty())
                Text(problem, Modifier.padding(horizontal = 20.dp, vertical = 8.dp), color = Red)
            Column(
                Modifier.fillMaxWidth()
                    .weight(1f, fill = false)
                    .verticalScroll(rememberScrollState())
                    .padding(20.dp),
                verticalArrangement = Arrangement.spacedBy(20.dp),
            ) {
                EditorField("파일 이름", name, enabled = !busy) { name = it }
                if (text != null)
                    EditorField("내용", content, enabled = !busy, lines = 6) { content = it }
                if (annotation != null) {
                    EditorField(
                        "카테고리",
                        tags,
                        enabled = !busy,
                        focus = initialField == "카테고리",
                        hint = "쉼표로 구분해 여러 개를 입력하세요",
                    ) {
                        tags = it
                    }
                    EditorField(
                        "메모",
                        memo,
                        enabled = !busy,
                        focus = initialField == "메모",
                        lines = 3,
                    ) {
                        memo = it
                    }
                }
            }
        }
    }
}

@Composable
private fun EditorField(
    label: String,
    value: String,
    enabled: Boolean,
    lines: Int = 1,
    hint: String? = null,
    focus: Boolean = false,
    update: (String) -> Unit,
) {
    val requester = remember { FocusRequester() }
    LaunchedEffect(focus) { if (focus) requester.requestFocus() }
    Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
        Text(label, fontSize = 14.sp, fontWeight = FontWeight.Medium, color = Ink)
        OutlinedTextField(
            value,
            update,
            Modifier.fillMaxWidth().focusRequester(requester).semantics {
                contentDescription = label
            },
            enabled = enabled,
            singleLine = lines == 1,
            minLines = lines,
            maxLines = if (lines == 1) 1 else 12,
            shape = RoundedCornerShape(10.dp),
            colors =
                OutlinedTextFieldDefaults.colors(
                    unfocusedBorderColor = Rule,
                    focusedBorderColor = Blue,
                ),
            placeholder =
                if (hint != null) ({ Text(hint, fontSize = 14.sp, color = Muted) }) else null,
        )
    }
}

// MediaPlayer requests arbitrary byte ranges. Keep a single authenticated block in memory.
private class MediaSource(val api: Client, val path: String) : MediaDataSource() {
    private var start = -1L
    private var data = byteArrayOf()
    private var length = -1L

    @Synchronized
    override fun readAt(position: Long, buffer: ByteArray, offset: Int, size: Int): Int {
        if (length >= 0 && position >= length) return -1
        if (start < 0 || position !in start until start + data.size) {
            try {
                val response =
                    api.exchange(
                        path,
                        range = "bytes=$position-${position+1048575}",
                        limit = 1048576,
                    )
                length =
                    response.headers["X-Original-Range"]?.substringAfterLast('/')?.toLongOrNull()
                        ?: response.data.size.toLong()
                start = position
                data = response.data
            } catch (e: Exception) {
                throw IOException(e)
            }
        }
        val index = (position - start).toInt()
        val count = minOf(size, data.size - index)
        if (count <= 0) return -1
        data.copyInto(buffer, offset, index, index + count)
        return count
    }

    override fun getSize() = length

    override fun close() {}
}

@Composable
fun Drive.Player(f: FileItem, video: Boolean) {
    val player = remember { MediaPlayer() }
    var playing by remember { mutableStateOf(false) }
    var ready by remember { mutableStateOf(false) }
    var failed by remember { mutableStateOf(false) }
    var position by remember { mutableFloatStateOf(0f) }
    var duration by remember { mutableIntStateOf(1) }
    var scrubbing by remember { mutableStateOf(false) }
    var aspect by remember { mutableFloatStateOf(16f / 9f) }
    val surface = remember { SurfaceView(activity) }
    DisposableEffect(Unit) {
        val callback =
            object : SurfaceHolder.Callback {
                override fun surfaceCreated(holder: SurfaceHolder) {
                    player.setDisplay(holder)
                }

                override fun surfaceChanged(holder: SurfaceHolder, format: Int, w: Int, h: Int) {}

                override fun surfaceDestroyed(holder: SurfaceHolder) {
                    player.setDisplay(null)
                }
            }
        if (video) surface.holder.addCallback(callback)
        runCatching {
                player.setOnPreparedListener {
                    duration = it.duration.coerceAtLeast(1)
                    ready = true
                }
                player.setOnVideoSizeChangedListener { _, width, height ->
                    if (width > 0 && height > 0) aspect = width.toFloat() / height
                }
                player.setOnCompletionListener {
                    playing = false
                    position = 0f
                }
                player.setOnErrorListener { _, _, _ ->
                    failed = true
                    ready = false
                    playing = false
                    true
                }
                player.setDataSource(MediaSource(api, f.url("preview")))
                player.prepareAsync()
            }
            .onFailure { failed = true }
        onDispose {
            surface.holder.removeCallback(callback)
            player.release()
        }
    }
    LifecycleEventEffect(Lifecycle.Event.ON_PAUSE) {
        if (ready && playing) {
            player.pause()
            playing = false
        }
    }
    LaunchedEffect(playing) {
        while (playing) {
            if (!scrubbing) position = player.currentPosition.toFloat() / duration
            delay(500)
        }
    }
    if (failed) {
        DocumentSymbol(f, "이 기기에서 재생할 수 없는 파일입니다.")
        return
    }
    Column(Modifier.fillMaxWidth(), horizontalAlignment = Alignment.CenterHorizontally) {
        if (video)
            Box(
                Modifier.fillMaxWidth().background(Color.Black),
                contentAlignment = Alignment.Center,
            ) {
                AndroidView({ surface }, Modifier.heightIn(max = 360.dp).aspectRatio(aspect))
            }
        else FileArtwork(f, Modifier.padding(top = 24.dp).size(62.dp))
        if (!ready)
            CircularProgressIndicator(Modifier.padding(16.dp).size(24.dp), strokeWidth = 2.dp)
        else
            Row(
                Modifier.fillMaxWidth()
                    .padding(start = 6.dp, end = 14.dp, top = 6.dp, bottom = 6.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Tool(
                    if (playing) Icons.Outlined.Pause else Icons.Outlined.PlayArrow,
                    if (playing) "일시 정지" else "재생",
                    Blue,
                ) {
                    if (playing) player.pause() else player.start()
                    playing = !playing
                }
                Slider(
                    position.coerceIn(0f, 1f),
                    {
                        scrubbing = true
                        position = it
                    },
                    Modifier.weight(1f),
                    onValueChangeFinished = {
                        player.seekTo((position * duration).toInt())
                        scrubbing = false
                    },
                )
                Text(
                    "${timestamp((position*duration).toInt())} / ${timestamp(duration)}",
                    Modifier.padding(start = 8.dp),
                    fontSize = 12.sp,
                    color = Muted,
                )
            }
    }
}

private fun timestamp(ms: Int): String {
    val seconds = ms / 1000
    return "${seconds/60}:${(seconds%60).toString().padStart(2,'0')}"
}
