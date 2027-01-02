package org.minicloud.android

import androidx.activity.compose.BackHandler
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.*
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.shape.*
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.*
import androidx.compose.material.icons.filled.Folder
import androidx.compose.material.icons.filled.Star
import androidx.compose.material.icons.outlined.*
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.*
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.*
import androidx.lifecycle.*
import androidx.window.layout.*
import kotlinx.coroutines.*

data class Section(val id: String, val title: String, val icon: ImageVector)

val sections =
    with(Icons.Outlined) {
        listOf(
            Section("", "내 파일", Folder),
            Section("recent", "최근", Schedule),
            Section("favorites", "즐겨찾기", StarBorder),
            Section("categories", "카테고리", Icons.AutoMirrored.Outlined.Label),
            Section("image", "이미지", Image),
            Section("document", "문서", Description),
            Section("video", "동영상", Videocam),
            Section("audio", "오디오", Headphones),
            Section("trash", "휴지통", DeleteOutline),
        )
    }
private val tabs = sections.take(3) + Section("more", "더보기", Icons.Outlined.Menu)

@Composable
fun Tool(icon: ImageVector, label: String, color: Color = Ink, action: () -> Unit) {
    IconButton(onClick = action) { Icon(icon, label, tint = color) }
}

@Composable
fun Line(
    value: String,
    modifier: Modifier = Modifier,
    bold: Boolean = false,
    color: Color = Ink,
    size: Int = 16,
) {
    Text(
        value,
        modifier,
        color,
        fontSize = size.sp,
        fontWeight = if (bold) FontWeight.SemiBold else FontWeight.Normal,
        lineHeight = (size + 5).sp,
        letterSpacing = (-.15).sp,
        maxLines = 1,
        overflow = TextOverflow.Ellipsis,
    )
}

@Composable
fun Drive.Storage() {
    Column(
        Modifier.fillMaxWidth().padding(12.dp),
        verticalArrangement = Arrangement.spacedBy(9.dp),
    ) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Icon(Icons.Outlined.Storage, null, tint = Muted, modifier = Modifier.size(18.dp))
            Line("Mac 저장 공간", Modifier.padding(start = 8.dp).weight(1f), true, size = 14)
            if (storage.isNotEmpty()) Line("${(usage*100).toInt()}%", color = Muted, size = 13)
        }
        LinearProgressIndicator(
            progress = { usage },
            modifier = Modifier.fillMaxWidth().height(5.dp).clip(CircleShape),
            color = Blue,
            trackColor = Rule,
            gapSize = 0.dp,
            drawStopIndicator = {},
        )
        Text(storage.ifEmpty { "용량 확인 중" }, fontSize = 12.sp, lineHeight = 18.sp, color = Muted)
    }
}

@Composable
fun Drive.AppMark(size: Dp = 32.dp) {
    IconButton({ dialog = "서버" }) {
        Image(painterResource(R.drawable.cloud), "서버 연결 관리", Modifier.size(size).clip(CircleShape))
    }
}

@Composable
private fun Drive.Tab(s: Section, modifier: Modifier) {
    val active =
        when (s.id) {
            "more" -> tabs.none { it.id == location.kind }
            else -> s.id == location.kind
        }
    val tint = if (active) Blue else Color(0xff626974)
    val icon =
        when {
            !active -> s.icon
            s.id == "" -> Icons.Filled.Folder
            s.id == "favorites" -> Icons.Filled.Star
            else -> s.icon
        }
    Column(
        modifier
            .selectable(selected = active, role = Role.Tab) {
                if (s.id == "more") dialog = "더보기" else root(s.id)
            }
            .heightIn(min = 64.dp)
            .padding(vertical = 8.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.Center,
    ) {
        Icon(icon, null, Modifier.size(25.dp), tint)
        Spacer(Modifier.height(4.dp))
        Line(s.title, bold = active, color = tint, size = 12)
    }
}

@Composable
fun Drive.BottomTabs() {
    HorizontalDivider(color = Rule, thickness = .7.dp)
    Row(Modifier.fillMaxWidth()) { tabs.forEach { Tab(it, Modifier.weight(1f)) } }
}

@Composable
private fun Drive.Sidebar(modifier: Modifier, rail: Boolean = false) {
    Column(
        modifier
            .fillMaxHeight()
            .background(if (rail) Color.White else Color(0xfff7f8fa))
            .verticalScroll(rememberScrollState())
            .padding(horizontal = if (rail) 4.dp else 14.dp, vertical = 12.dp)
    ) {
        if (rail) {
            Box(
                Modifier.fillMaxWidth().padding(bottom = 12.dp),
                contentAlignment = Alignment.Center,
            ) {
                AppMark()
            }
            tabs.forEach { Tab(it, Modifier.fillMaxWidth().clip(RoundedCornerShape(12.dp))) }
            return@Column
        }
        Row(
            Modifier.fillMaxWidth()
                .clickable { dialog = "서버" }
                .padding(horizontal = 12.dp, vertical = 10.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Image(
                painterResource(R.drawable.cloud),
                null,
                Modifier.size(32.dp).clip(RoundedCornerShape(9.dp)),
            )
            Text(
                "minicloud",
                Modifier.padding(start = 10.dp),
                fontWeight = FontWeight.Bold,
                fontSize = 22.sp,
                letterSpacing = (-.8).sp,
            )
        }
        Spacer(Modifier.height(6.dp))
        @Composable
        fun destination(
            label: String,
            icon: ImageVector,
            active: Boolean = false,
            click: () -> Unit,
        ) {
            Row(
                Modifier.fillMaxWidth()
                    .clip(RoundedCornerShape(10.dp))
                    .background(if (active) Color(0xffe4edfe) else Color.Transparent)
                    .selectable(active, onClick = click)
                    .heightIn(min = 48.dp)
                    .padding(horizontal = 14.dp, vertical = 10.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Icon(
                    icon,
                    null,
                    tint = if (active) Blue else Muted,
                    modifier = Modifier.size(22.dp),
                )
                Line(label, Modifier.padding(start = 14.dp), active, if (active) Blue else Ink, 15)
            }
        }
        sections.forEachIndexed { i, s ->
            if (i == 4 || i == 8)
                HorizontalDivider(
                    Modifier.padding(horizontal = 12.dp, vertical = 7.dp),
                    color = Rule,
                )
            destination(s.title, s.icon, location.kind == s.id && location.tag.isEmpty()) {
                root(s.id)
            }
            if (s.id == "categories")
                pins.sorted().forEach { tag ->
                    destination(tag, Icons.Outlined.PushPin, location.tag == tag) {
                        navigate(Location("categories", tag = tag))
                    }
                }
        }
        destination("전송 내역", Icons.Outlined.SwapVert) { dialog = "전송" }
        destination("설정", Icons.Outlined.Settings) { dialog = "설정" }
        Spacer(Modifier.weight(1f))
        HorizontalDivider(Modifier.padding(horizontal = 12.dp, vertical = 10.dp), color = Rule)
        Box(Modifier.fillMaxWidth().clickable(onClickLabel = "서버 연결 관리") { dialog = "서버" }) {
            Storage()
        }
    }
}

@Composable
fun Workspace(activity: MainActivity, api: Client) {
    val scope = rememberCoroutineScope()
    val drive = remember { Drive(activity, api, scope) }
    val layout =
        remember { WindowInfoTracker.getOrCreate(activity).windowLayoutInfo(activity) }
            .collectAsState(null)
    val fold =
        layout.value?.displayFeatures?.filterIsInstance<FoldingFeature>()?.firstOrNull {
            it.isSeparating
        }
    with(drive) {
        LaunchedEffect(api) {
            activity.lifecycle.repeatOnLifecycle(Lifecycle.State.STARTED) {
                while (isActive) {
                    try {
                        api.changes().collect { revision++ }
                    } catch (e: Expired) {
                        report(e)
                        return@repeatOnLifecycle
                    } catch (e: java.io.IOException) {
                        revision++
                        delay(3000)
                    }
                }
            }
        }
        LaunchedEffect(location, revision) {
            activity.lifecycle.repeatOnLifecycle(Lifecycle.State.STARTED) {
                if (location.query.isNotEmpty()) delay(260)
                while (isActive) {
                    refresh()
                    delay(20000)
                }
            }
        }
        BackHandler(
            dialog.isNotEmpty() || choosing || detail != null || hasParent || location != Location()
        ) {
            back()
        }
        var destination by remember { mutableStateOf("") }
        val picker =
            rememberLauncherForActivityResult(ActivityResultContracts.OpenMultipleDocuments()) {
                uris ->
                if (uris.isNotEmpty() && activity.client === api) {
                    upload(uris, destination)
                    dialog = "전송"
                }
            }
        val uploadFiles = {
            destination = location.path
            picker.launch(arrayOf("*/*"))
        }
        if (dialog == "scan") {
            Scanner(activity, { dialog = "" }, ::scan)
            return
        }
        BoxWithConstraints(Modifier.fillMaxSize().background(Color.White)) {
            val vertical = fold?.orientation == FoldingFeature.Orientation.VERTICAL
            val horizontal = fold?.orientation == FoldingFeature.Orientation.HORIZONTAL
            val density = LocalDensity.current
            val ime = WindowInsets.ime.getBottom(density) > 0
            val height = maxHeight
            val sideWidth =
                when {
                    fold != null -> 0.dp
                    maxWidth >= 1050.dp -> 242.dp
                    maxWidth >= 780.dp -> 80.dp
                    else -> 0.dp
                }
            val width = maxWidth - sideWidth
            val split = vertical || horizontal || width >= 700.dp && detail != null
            val first =
                with(density) {
                    when {
                        vertical ->
                            (fold!!.bounds.left.toDp() -
                                    WindowInsets.safeDrawing
                                        .getLeft(this, LayoutDirection.Ltr)
                                        .toDp())
                                .coerceIn(0.dp, maxWidth)
                        horizontal ->
                            (fold!!.bounds.top.toDp() - WindowInsets.statusBars.getTop(this).toDp())
                                .coerceIn(0.dp, height)
                        else -> width - (width * .44f).coerceIn(336.dp, 520.dp)
                    }
                }
            val hasSidebar = sideWidth > 0.dp || fold != null && detail == null
            @Composable
            fun other(modifier: Modifier) {
                val f = detail
                if (f != null) key(f) { Details(f, modifier) } else Sidebar(modifier)
            }
            if (horizontal) {
                Column {
                    Browser(Modifier.height(first), hasSidebar, first < 490.dp, ime, uploadFiles)
                    Spacer(Modifier.height(with(density) { fold!!.bounds.height().toDp() }))
                    other(Modifier.weight(1f))
                }
            } else
                Row {
                    if (sideWidth > 0.dp) {
                        Sidebar(Modifier.width(sideWidth), rail = sideWidth < 100.dp)
                        VerticalDivider(color = Rule)
                    }
                    if (detail == null || split) {
                        Browser(
                            if (split) Modifier.width(first) else Modifier.weight(1f),
                            hasSidebar,
                            height < 490.dp,
                            ime,
                            uploadFiles,
                        )
                    }
                    if (vertical)
                        Spacer(Modifier.width(with(density) { fold!!.bounds.width().toDp() }))
                    else if (split) VerticalDivider(color = Rule)
                    if (split || detail != null) other(Modifier.weight(1f))
                }
            Dialogs()
            request?.let { ApprovalPrompt(it) }
            if (busy) LinearProgressIndicator(Modifier.fillMaxWidth())
            val bottomBar =
                when {
                    ime -> 0.dp
                    choosing || (!hasSidebar && height >= 490.dp && detail == null) -> 64.dp
                    else -> 0.dp
                }
            val buttonSpace =
                if (location.browsing && detail == null && !choosing && !ime) 78.dp else 0.dp
            SnackbarHost(
                messages,
                Modifier.align(Alignment.BottomCenter).padding(bottom = bottomBar + buttonSpace),
            )
        }
    }
}
