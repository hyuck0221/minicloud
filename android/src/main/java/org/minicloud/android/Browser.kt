package org.minicloud.android

import androidx.compose.animation.core.animateDpAsState
import androidx.compose.animation.core.tween
import androidx.compose.foundation.*
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.grid.*
import androidx.compose.foundation.shape.*
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.*
import androidx.compose.material.icons.outlined.*
import androidx.compose.material3.*
import androidx.compose.material3.pulltorefresh.PullToRefreshBox
import androidx.compose.runtime.*
import androidx.compose.ui.*
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.input.nestedscroll.*
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.TextRange
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.TextFieldValue
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.*
import kotlinx.coroutines.*

private val Location.filtered
    get() = query.isNotEmpty() || filters.isNotEmpty()
private val Location.special
    get() = kind == "categories" || kind == "trash"

@Composable
private fun Drive.TitleBar(side: Boolean, short: Boolean) {
    val loc = location
    val title =
        loc.tag.ifEmpty {
            loc.path.substringAfterLast('/').ifEmpty { sections.first { it.id == loc.kind }.title }
        }
    val back = hasParent || loc.filtered
    val narrow = short && !side
    Row(
        Modifier.fillMaxWidth()
            .heightIn(min = if (short) 52.dp else 66.dp)
            .padding(start = if (back || narrow) 4.dp else 21.dp, end = 10.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        if (back) Tool(Icons.AutoMirrored.Outlined.ArrowBack, "뒤로") { back() }
        else if (narrow) Tool(Icons.Outlined.Menu, "탐색") { dialog = "탐색" }
        Text(
            title,
            Modifier.weight(1f),
            color = Ink,
            letterSpacing = (-.75).sp,
            fontSize = if (short || back) 21.sp else 27.sp,
            fontWeight = FontWeight.Bold,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
        )
        val pending = transfers.count { !it.done }
        if (pending > 0)
            Box {
                Tool(Icons.Outlined.SwapVert, "전송 내역", Blue) { dialog = "전송" }
                Badge(Modifier.align(Alignment.TopEnd).padding(top = 3.dp), containerColor = Blue) {
                    Text(pending.toString())
                }
            }
        Tool(Icons.Outlined.QrCodeScanner, "QR 승인") {
            if (!busy) dialog = if (api.approval == null) "승인 권한" else "scan"
        }
        if (narrow && back) Tool(Icons.Outlined.Menu, "탐색") { dialog = "탐색" }
        else if (!side) AppMark(31.dp) else Tool(Icons.Outlined.MoreHoriz, "더보기") { dialog = "더보기" }
    }
}

@Composable
private fun Drive.SelectionHeader() {
    val all = selected.isNotEmpty() && selected.size == files.size
    Row(
        Modifier.fillMaxWidth().background(Pale).padding(horizontal = 6.dp).heightIn(min = 60.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Tool(Icons.Outlined.Close, "선택 해제") { endSelection() }
        Line(
            if (selected.isEmpty()) "항목 선택" else "${selected.size}개 선택",
            Modifier.weight(1f),
            true,
            size = 18,
        )
        TextButton({ selected = if (all) emptySet() else files.toSet() }) {
            Text(if (all) "전체 해제" else if (total > files.size) "페이지 전체 선택" else "전체 선택")
        }
    }
}

@Composable
private fun Drive.SelectionActions() {
    HorizontalDivider(color = Rule)
    Row(
        Modifier.fillMaxWidth().heightIn(min = 64.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.SpaceEvenly,
    ) {
        @Composable
        fun RowScope.action(
            icon: ImageVector,
            label: String,
            tint: Color = Ink,
            click: () -> Unit,
        ) {
            Column(
                Modifier.weight(1f)
                    .clickable(role = Role.Button, onClick = click)
                    .padding(vertical = 10.dp),
                horizontalAlignment = Alignment.CenterHorizontally,
                verticalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                Icon(icon, null, tint = tint)
                Line(label, color = tint, size = 12)
            }
        }
        when {
            selected.isEmpty() -> Text("작업할 항목을 선택하세요", color = Muted, fontSize = 14.sp)
            location.kind == "trash" -> {
                action(Icons.Outlined.Restore, "복원") { change("restore", selected) }
                action(Icons.Outlined.DeleteForever, "영구 삭제", Red) { dialog = "영구 삭제" }
            }
            location.catalog -> {
                if (selected.size == 1) action(Icons.Outlined.Edit, "이름 변경") { dialog = "이름 변경" }
                action(Icons.Outlined.DeleteOutline, "카테고리 삭제", Red) { dialog = "카테고리 삭제" }
            }
            selected.any { it.deleted } ->
                action(Icons.AutoMirrored.Outlined.LabelOff, "카테고리 해제") { dialog = "카테고리 해제" }
            else -> {
                action(
                    Icons.Outlined.Download,
                    if (selected.singleOrNull()?.dir == false) "다운로드" else "ZIP 다운로드",
                ) {
                    download(selected)
                    dialog = "전송"
                }
                action(Icons.AutoMirrored.Outlined.DriveFileMove, "이동") { dialog = "이동" }
                action(Icons.Outlined.DeleteOutline, "삭제", Red) { dialog = "휴지통으로 이동" }
                action(Icons.Outlined.MoreHoriz, "더보기") { dialog = "작업" }
            }
        }
    }
}

@Composable
private fun Drive.PathBar() {
    val parts = location.path.split('/')
    val scroll = rememberScrollState()
    LaunchedEffect(location.path) { scroll.scrollTo(scroll.maxValue) }
    Row(
        Modifier.fillMaxWidth().horizontalScroll(scroll).padding(horizontal = 13.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        @Composable
        fun segment(title: String, path: String) {
            Line(
                title,
                Modifier.clickable { navigate(Location(path = path)) }.padding(8.dp),
                color = if (path == location.path) Muted else Blue,
                size = 14,
            )
        }
        segment("내 파일", "")
        parts.forEachIndexed { i, name ->
            Icon(Icons.AutoMirrored.Outlined.KeyboardArrowRight, null, Modifier.size(15.dp), Muted)
            segment(name, parts.take(i + 1).joinToString("/"))
        }
    }
}

@Composable
private fun Drive.SearchField(ime: Boolean, onFocus: (Boolean) -> Unit) {
    val loc = location
    val focus = LocalFocusManager.current
    // Keep the input method's composing span while Hangul syllables are being combined.
    var input by remember { mutableStateOf(TextFieldValue(loc.query, TextRange(loc.query.length))) }
    LaunchedEffect(loc.query) {
        if (input.text != loc.query) input = TextFieldValue(loc.query, TextRange(loc.query.length))
    }
    Row(
        Modifier.fillMaxWidth()
            .padding(start = 18.dp, end = if (ime) 4.dp else 18.dp, top = 4.dp, bottom = 4.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        BasicTextField(
            input,
            { next ->
                input = next
                if (next.text != loc.query) navigate(loc.copy(query = next.text, page = 0), false)
            },
            Modifier.weight(1f)
                .onFocusChanged { onFocus(it.isFocused) }
                .background(Mist, RoundedCornerShape(13.dp)),
            enabled = dialog.isEmpty(),
            singleLine = true,
            cursorBrush = SolidColor(Blue),
            textStyle =
                MaterialTheme.typography.bodyLarge.copy(color = Ink, letterSpacing = (-.2).sp),
            keyboardOptions = KeyboardOptions(imeAction = ImeAction.Search),
            keyboardActions = KeyboardActions(onSearch = { focus.clearFocus() }),
            decorationBox = { field ->
                Row(
                    Modifier.heightIn(min = 48.dp).padding(start = 14.dp, end = 3.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Icon(Icons.Outlined.Search, null, Modifier.size(22.dp), Muted)
                    Box(Modifier.weight(1f).padding(horizontal = 9.dp, vertical = 6.dp)) {
                        if (input.text.isEmpty())
                            Line(if (loc.catalog) "카테고리 검색" else "파일 검색", color = Muted, size = 15)
                        field()
                    }
                    if (input.text.isNotEmpty())
                        Tool(Icons.Outlined.Cancel, "검색어 지우기", Muted) {
                            input = TextFieldValue("")
                            navigate(loc.copy(query = "", page = 0), false)
                        }
                    if (!loc.special)
                        Box {
                            Tool(
                                Icons.Outlined.Tune,
                                "검색 필터",
                                if (loc.filters.isEmpty()) Muted else Blue,
                            ) {
                                focus.clearFocus()
                                dialog = "검색 필터"
                            }
                            if (loc.filters.isNotEmpty())
                                Box(
                                    Modifier.align(Alignment.TopEnd)
                                        .padding(8.dp)
                                        .size(7.dp)
                                        .background(Blue, CircleShape)
                                )
                        }
                }
            },
        )
        if (ime)
            TextButton({
                focus.clearFocus()
                navigate(loc.copy(query = "", page = 0), false)
            }) {
                Text("취소")
            }
    }
}

@Composable
private fun Drive.ListControls(inline: Boolean) {
    val loc = location
    Row(
        Modifier.heightIn(min = 52.dp).padding(start = if (inline) 0.dp else 12.dp, end = 6.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        if (!loc.special) {
            val field =
                when (loc.sort) {
                    "Modified" -> "수정일"
                    "Size" -> "크기"
                    "Rank" -> "관련도"
                    else -> "이름"
                }
            Row(
                Modifier.clickable(role = Role.Button, onClickLabel = "정렬") { dialog = "정렬" }
                    .heightIn(min = 48.dp)
                    .padding(horizontal = 9.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Line(field, bold = true, size = 14)
                Icon(
                    if (loc.desc || loc.sort == "Rank") Icons.Outlined.ArrowDownward
                    else Icons.Outlined.ArrowUpward,
                    if (loc.desc || loc.sort == "Rank") "내림차순" else "오름차순",
                    Modifier.padding(start = 4.dp).size(16.dp),
                )
            }
        }
        if (!loading && (loc.filtered || loc.special))
            Line("${total}개", Modifier.padding(start = 6.dp), color = Muted, size = 13)
        if (!inline) Spacer(Modifier.weight(1f))
        if (files.isNotEmpty()) {
            TextButton({
                detail = null
                choosing = true
            }) {
                Line("선택", color = Ink, size = 14)
            }
        }
        Tool(
            if (grid) Icons.AutoMirrored.Outlined.ViewList else Icons.Outlined.GridView,
            if (grid) "목록 보기" else "격자 보기",
        ) {
            switchView()
        }
    }
}

@Composable
private fun Drive.PageControls() {
    val loc = location
    Row(
        Modifier.fillMaxWidth(),
        horizontalArrangement = Arrangement.Center,
        verticalAlignment = Alignment.CenterVertically,
    ) {
        TextButton({ navigate(loc.copy(page = loc.page - 1), false) }, enabled = loc.page > 0) {
            Text("이전")
        }
        Line("${loc.page+1} / ${(total+49)/50}", color = Muted, size = 14)
        TextButton(
            { navigate(loc.copy(page = loc.page + 1), false) },
            enabled = (loc.page + 1) * 50 < total,
        ) {
            Text("다음")
        }
    }
}

@Composable
fun Drive.Browser(
    modifier: Modifier,
    side: Boolean,
    short: Boolean,
    ime: Boolean,
    uploadFiles: () -> Unit,
) {
    val loc = location
    val focus = LocalFocusManager.current
    var focused by remember { mutableStateOf(false) }
    val searching = focused && ime && dialog.isEmpty()
    LaunchedEffect(choosing, detail, loc.path, loc.kind, dialog) { focus.clearFocus() }
    Column(modifier.fillMaxHeight().background(Color.White)) {
        if (choosing) SelectionHeader()
        else {
            if (!searching) TitleBar(side, short)
            if (loc.path.isNotEmpty() && !short && !searching) PathBar()
            BoxWithConstraints(Modifier.fillMaxWidth()) {
                val inline = short && maxWidth >= 570.dp
                Column {
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Box(Modifier.weight(1f)) { SearchField(searching) { focused = it } }
                        if (!searching && inline) ListControls(true)
                    }
                    if (!searching && !inline) ListControls(false)
                }
            }
        }
        if (failure.isNotEmpty()) {
            Row(
                Modifier.padding(horizontal = 18.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text(failure, Modifier.weight(1f), color = Red, fontSize = 14.sp)
                TextButton({ revision++ }) { Text("재시도") }
            }
        }
        FilePane(
            Modifier.weight(1f),
            loc.browsing && !searching && !choosing && failure.isEmpty(),
            short,
            uploadFiles,
        )
        if (!searching && total > 50 && !loc.special && !choosing) PageControls()
        if (choosing) SelectionActions() else if (!side && !searching && !short) BottomTabs()
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun Drive.FilePane(
    modifier: Modifier,
    actions: Boolean,
    short: Boolean,
    uploadFiles: () -> Unit,
) {
    val density = LocalDensity.current
    val state = scroll
    var raised by remember(state, actions, grid, short, files.size) { mutableStateOf(true) }
    val listener =
        remember(state, actions, density, grid, short, files.size) {
            object : NestedScrollConnection {
                var dy = 0f
                val threshold = with(density) { 8.dp.toPx() }

                override fun onPostScroll(
                    consumed: Offset,
                    available: Offset,
                    source: NestedScrollSource,
                ): Offset {
                    val y =
                        if (available.y > 0f && !state.canScrollBackward) available.y
                        else consumed.y
                    if (y * dy < 0) dy = 0f
                    dy += y
                    if (kotlin.math.abs(dy) >= threshold) {
                        raised = dy > 0
                        dy = 0f
                    }
                    return Offset.Zero
                }
            }
        }
    // Resizing the viewport during the slide can itself change canScrollForward.
    // Only genuine scroll gestures decide the direction.
    val visible = actions && raised
    val height = if (short) 64.dp else 78.dp
    val inset by
        animateDpAsState(
            if (visible) height else 0.dp,
            tween(if (visible) 210 else 165),
            label = "파일 작업",
        )
    var refreshing by remember { mutableStateOf(false) }
    val scope = rememberCoroutineScope()
    BoxWithConstraints(modifier.fillMaxWidth().clipToBounds()) {
        val paneWidth = maxWidth
        val columns = if (grid) GridCells.Adaptive(146.dp) else GridCells.Fixed(1)
        val showGrid = grid
        PullToRefreshBox(
            isRefreshing = refreshing,
            onRefresh = {
                if (!refreshing)
                    scope.launch {
                        refreshing = true
                        try {
                            refresh()
                        } finally {
                            refreshing = false
                        }
                    }
            },
            modifier = Modifier.fillMaxSize().padding(bottom = inset),
        ) {
            LazyVerticalGrid(
                columns,
                Modifier.fillMaxSize().nestedScroll(listener),
                state = state,
                contentPadding =
                    if (grid) PaddingValues(horizontal = 16.dp, vertical = 6.dp)
                    else PaddingValues(bottom = 6.dp),
                horizontalArrangement = Arrangement.spacedBy(14.dp),
                verticalArrangement = Arrangement.spacedBy(if (grid) 10.dp else 0.dp),
            ) {
                items(files, key = { it.path }) { f -> FileEntry(f, showGrid, paneWidth >= 680.dp) }
            }
            if (files.isEmpty() && !loading && failure.isEmpty())
                EmptyFolder(Modifier.align(Alignment.Center))
            if (loading) LinearProgressIndicator(Modifier.fillMaxWidth().height(2.dp))
        }
        if (inset > 0.dp) {
            val diameter = if (short) 48.dp else 56.dp
            Row(
                Modifier.align(Alignment.BottomCenter)
                    .offset { IntOffset(0, (height - inset).roundToPx()) }
                    .height(height),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(14.dp),
            ) {
                @Composable
                fun action(icon: ImageVector, label: String, primary: Boolean, click: () -> Unit) {
                    FloatingActionButton(
                        click,
                        Modifier.size(diameter),
                        shape = CircleShape,
                        containerColor = if (primary) Blue else Pale,
                        contentColor = if (primary) Color.White else Blue,
                        elevation = FloatingActionButtonDefaults.elevation(2.dp, 4.dp, 2.dp, 2.dp),
                    ) {
                        Icon(icon, label, Modifier.size(26.dp))
                    }
                }
                action(Icons.Outlined.CreateNewFolder, "새 폴더", false) { dialog = "새 폴더" }
                action(Icons.Outlined.FileUpload, "업로드", true, uploadFiles)
            }
        }
    }
}
