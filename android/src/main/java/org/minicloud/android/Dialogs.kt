package org.minicloud.android

import android.app.DatePickerDialog
import android.os.SystemClock
import androidx.compose.foundation.*
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.*
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.*
import androidx.compose.material.icons.outlined.*
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.*
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.TextRange
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.TextFieldValue
import androidx.compose.ui.unit.*
import java.time.LocalDate
import java.time.ZoneId
import kotlinx.coroutines.delay
import org.json.JSONObject

private val fieldShape = RoundedCornerShape(10.dp)

@Composable
fun Choice(title: String, icon: ImageVector, color: Color = Ink, click: () -> Unit) {
    Row(
        Modifier.fillMaxWidth()
            .heightIn(min = 52.dp)
            .clickable(role = Role.Button, onClick = click)
            .padding(horizontal = 22.dp, vertical = 10.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(18.dp),
    ) {
        Icon(icon, null, Modifier.size(23.dp), tint = if (color == Ink) Muted else color)
        Line(title, color = color)
    }
}

@Composable
private fun RuleLine() {
    HorizontalDivider(Modifier.padding(horizontal = 20.dp, vertical = 6.dp), color = Rule)
}

@Composable
private fun PrimaryAction(
    label: String,
    enabled: Boolean = true,
    destructive: Boolean = false,
    click: () -> Unit,
) {
    Button(
        onClick = click,
        enabled = enabled,
        modifier = Modifier.fillMaxWidth().heightIn(min = 50.dp),
        shape = fieldShape,
        colors = ButtonDefaults.buttonColors(containerColor = if (destructive) Red else Blue),
    ) {
        Text(label, fontSize = 16.sp, fontWeight = FontWeight.SemiBold)
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun Drive.Dialogs() {
    val title = dialog
    if (title.isEmpty() || title == "scan") return
    val close = { if (!busy) dialog = "" }
    if (title == "설정") {
        updates.SettingsDialog(close)
        return
    }
    if (title == "작업" && selected.isEmpty()) {
        LaunchedEffect(Unit) { close() }
        return
    }
    val locked by rememberUpdatedState(busy)
    ModalBottomSheet(
        onDismissRequest = close,
        containerColor = Color.White,
        contentColor = Ink,
        shape = RoundedCornerShape(topStart = 22.dp, topEnd = 22.dp),
        sheetState =
            rememberModalBottomSheetState(
                skipPartiallyExpanded = true,
                confirmValueChange = { it != SheetValue.Hidden || !locked },
            ),
        dragHandle = null,
    ) {
        Box(
            Modifier.align(Alignment.CenterHorizontally)
                .padding(top = 10.dp)
                .size(38.dp, 4.dp)
                .background(Rule, RoundedCornerShape(2.dp))
        )
        Row(
            Modifier.fillMaxWidth().padding(start = 20.dp, end = 8.dp, top = 6.dp, bottom = 4.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            val one = selected.singleOrNull()
            if (title == "작업" && one != null) {
                FileArtwork(one, Modifier.size(40.dp))
                Column(Modifier.weight(1f).padding(horizontal = 14.dp)) {
                    Line(one.name, bold = true, size = 17)
                    val info =
                        when {
                            one.count >= 0 -> "파일 ${one.count}개"
                            one.dir -> "폴더"
                            else -> size(one.size)
                        }
                    Line(
                        if (one.count >= 0) info else "$info   ·   ${one.date}",
                        color = Muted,
                        size = 13,
                    )
                }
            } else {
                val heading =
                    when (title) {
                        "작업" -> "${selected.size}개 선택"
                        "전송" -> "전송 내역"
                        "서버" -> "연결된 Mac"
                        "승인 권한" -> "QR 승인 설정"
                        else -> title
                    }
                Line(heading, Modifier.weight(1f), true, size = 20)
            }
            Tool(Icons.Outlined.Close, "닫기", Muted, close)
        }
        if (busy) LinearProgressIndicator(Modifier.fillMaxWidth())
        if (dialogError.isNotEmpty())
            Text(dialogError, Modifier.padding(horizontal = 20.dp, vertical = 8.dp), color = Red)
        key(title) {
            Column(
                Modifier.fillMaxWidth()
                    .verticalScroll(rememberScrollState())
                    .padding(bottom = 16.dp)
            ) {
                when (title) {
                    "탐색" -> {
                        sections.take(3).forEach { s -> Choice(s.title, s.icon) { root(s.id) } }
                        RuleLine()
                        MoreContent()
                    }
                    "더보기" -> MoreContent()
                    "서버" -> {
                        Text(
                            api.origin,
                            Modifier.padding(horizontal = 20.dp, vertical = 4.dp),
                            color = Muted,
                        )
                        Box(Modifier.padding(horizontal = 10.dp, vertical = 10.dp)) { Storage() }
                        Choice("설정", Icons.Outlined.Settings) { dialog = "설정" }
                        RuleLine()
                        Text(
                            "연결을 종료하면 진행 중인 전송이 중단됩니다. Mac에는 기기 등록이 유지됩니다.",
                            Modifier.padding(horizontal = 20.dp, vertical = 8.dp),
                            color = Muted,
                            lineHeight = 21.sp,
                            fontSize = 14.sp,
                        )
                        Choice("연결 종료 및 주소 변경", Icons.AutoMirrored.Outlined.Logout, Red) {
                            activity.disconnect()
                        }
                    }
                    "승인 권한" -> {
                        Text(
                            "화면 잠금을 설정하고 연결을 종료하세요. 앱과 Mac에서 이전 등록을 해제한 다음 QR 승인 권한을 켜고 다시 연결하세요.",
                            Modifier.padding(horizontal = 20.dp, vertical = 8.dp),
                            color = Muted,
                        )
                        Choice("서버 연결 관리", Icons.Outlined.DesktopMac, Blue) { dialog = "서버" }
                    }
                    "정렬" -> SortOptions()
                    "검색 필터" -> Filters()
                    "전송" -> TransferList()
                    "작업" -> Actions()
                    "새 폴더",
                    "이름 변경" -> NameInput(title == "새 폴더")
                    "이동",
                    "복사" ->
                        FolderPicker { dest ->
                            if (selected.isNotEmpty())
                                change(if (title == "이동") "move" else "copy", selected, dest = dest)
                        }
                    "영구 삭제",
                    "카테고리 해제",
                    "카테고리 삭제",
                    "암호화 해제",
                    "휴지통으로 이동" -> ConfirmChange(title)
                }
            }
        }
    }
}

@Composable
fun Drive.MoreContent() {
    Row(Modifier.fillMaxWidth().padding(horizontal = 8.dp, vertical = 4.dp)) {
        sections
            .filter { it.id in setOf("image", "document", "video", "audio") }
            .forEach { section ->
                Column(
                    Modifier.weight(1f)
                        .clickable(role = Role.Button) { root(section.id) }
                        .padding(vertical = 10.dp),
                    horizontalAlignment = Alignment.CenterHorizontally,
                    verticalArrangement = Arrangement.spacedBy(6.dp),
                ) {
                    Icon(
                        section.icon,
                        null,
                        Modifier.size(26.dp),
                        tint = if (location.kind == section.id) Blue else Ink,
                    )
                    Line(section.title, size = 14)
                }
            }
    }
    RuleLine()
    Choice("카테고리", Icons.AutoMirrored.Outlined.Label) { root("categories") }
    Choice("휴지통", Icons.Outlined.DeleteOutline) { root("trash") }
    RuleLine()
    val pending = transfers.count { !it.done }
    Choice(if (pending > 0) "전송 중 · ${pending}개" else "전송 내역", Icons.Outlined.SwapVert) {
        dialog = "전송"
    }
    Choice("QR로 브라우저 승인", Icons.Outlined.QrCodeScanner) {
        if (!busy) dialog = if (api.approval == null) "승인 권한" else "scan"
    }
    Choice("서버 연결 관리", Icons.Outlined.DesktopMac) { dialog = "서버" }
    Choice("설정", Icons.Outlined.Settings) { dialog = "설정" }
    Box(Modifier.padding(horizontal = 10.dp, vertical = 4.dp)) { Storage() }
    if (pins.isNotEmpty()) {
        RuleLine()
        Text(
            "고정한 카테고리",
            Modifier.padding(horizontal = 22.dp, vertical = 8.dp),
            fontWeight = FontWeight.Medium,
            fontSize = 14.sp,
            color = Muted,
        )
        pins.sorted().forEach { tag ->
            Choice(tag, Icons.Outlined.PushPin) { navigate(Location("categories", tag = tag)) }
        }
    }
}

@Composable
private fun Drive.SortOptions() {
    val loc = location
    @Composable
    fun option(label: String, field: String, desc: Boolean = false) {
        val active = loc.sort == field && loc.desc == desc
        Row(
            Modifier.fillMaxWidth()
                .heightIn(min = 52.dp)
                .clickable(role = Role.RadioButton) {
                    navigate(loc.copy(sort = field, desc = desc, page = 0), false)
                }
                .padding(horizontal = 22.dp, vertical = 10.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Line(label, Modifier.weight(1f), active, if (active) Blue else Ink)
            if (active) Icon(Icons.Outlined.Check, "선택됨", tint = Blue)
        }
    }
    option("이름 오름차순", "Name")
    option("이름 내림차순", "Name", true)
    RuleLine()
    option("최신순", "Modified", true)
    option("오래된순", "Modified")
    RuleLine()
    option("큰 파일순", "Size", true)
    option("작은 파일순", "Size")
    RuleLine()
    option("관련도순", "Rank")
}

@Composable
private fun Drive.TransferList() {
    if (transfers.isEmpty()) {
        Column(
            Modifier.fillMaxWidth().padding(vertical = 42.dp),
            horizontalAlignment = Alignment.CenterHorizontally,
        ) {
            Icon(Icons.Outlined.SwapVert, null, Modifier.size(32.dp), tint = Muted)
            Text("전송 내역이 없습니다", Modifier.padding(top = 10.dp), color = Muted)
        }
        return
    }
    LazyColumn(Modifier.heightIn(max = 440.dp)) {
        items(transfers) { t ->
            Row(
                Modifier.fillMaxWidth()
                    .padding(start = 20.dp, end = 8.dp, top = 12.dp, bottom = 12.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Column(Modifier.weight(1f)) {
                    Line(t.name, bold = true)
                    Text(
                        t.label,
                        Modifier.padding(vertical = 4.dp),
                        color = Muted,
                        fontSize = 13.sp,
                    )
                    if (!t.done) {
                        if (t.progress == 0f)
                            LinearProgressIndicator(Modifier.fillMaxWidth().height(3.dp))
                        else
                            LinearProgressIndicator(
                                { t.progress },
                                Modifier.fillMaxWidth().height(3.dp),
                            )
                    }
                }
                if (t.done) Tool(Icons.Outlined.Close, "내역에서 삭제", Muted) { transfers.remove(t) }
                else TextButton({ t.job.cancel() }) { Text("중지") }
            }
        }
    }
    if (transfers.any { it.done }) {
        RuleLine()
        TextButton({ transfers.removeAll { it.done } }, Modifier.fillMaxWidth()) {
            Text("종료된 내역 지우기")
        }
    }
}

@Composable
private fun Drive.Actions() {
    val loc = location
    val group = selected
    val one = group.singleOrNull()
    RuleLine()
    when {
        loc.catalog -> {
            if (one != null) {
                Choice(if (one.name in pins) "고정 해제" else "카테고리 고정", Icons.Outlined.PushPin) {
                    toggle(one)
                    dialog = ""
                }
                Choice("이름 변경", Icons.Outlined.Edit) { dialog = "이름 변경" }
            }
            Choice("카테고리 삭제", Icons.Outlined.DeleteOutline, Red) { dialog = "카테고리 삭제" }
        }
        loc.kind == "trash" -> {
            Choice("복원", Icons.Outlined.Restore) { change("restore", group) }
            Choice("영구 삭제", Icons.Outlined.DeleteForever, Red) { dialog = "영구 삭제" }
        }
        else -> {
            if (group.none { it.deleted }) {
                Choice(
                    if (one != null && !one.dir) "다운로드" else "ZIP 다운로드",
                    Icons.Outlined.Download,
                ) {
                    download(group)
                    dialog = "전송"
                }
                if (one != null) {
                    val starred = one.id in stars
                    Choice(
                        if (starred) "즐겨찾기 해제" else "즐겨찾기 추가",
                        if (starred) Icons.Outlined.Star else Icons.Outlined.StarOutline,
                    ) {
                        toggle(one)
                        dialog = ""
                    }
                    Choice("이름 변경", Icons.Outlined.Edit) { dialog = "이름 변경" }
                }
                Choice("이동", Icons.AutoMirrored.Outlined.DriveFileMove) { dialog = "이동" }
                Choice("복사", Icons.Outlined.ContentCopy) { dialog = "복사" }
                if (one != null)
                    Choice("원본 폴더 열기", Icons.Outlined.FolderOpen) {
                        navigate(Location(path = one.parent))
                    }
            }
            if (loc.tag.isNotEmpty())
                Choice("카테고리 해제", Icons.AutoMirrored.Outlined.LabelOff) { dialog = "카테고리 해제" }
            if (group.none { it.deleted }) {
                RuleLine()
                Choice("휴지통으로 이동", Icons.Outlined.DeleteOutline, Red) { dialog = "휴지통으로 이동" }
            }
        }
    }
}

@Composable
private fun Drive.NameInput(create: Boolean) {
    val one = selected.singleOrNull()
    val previous = if (create) "" else one?.name.orEmpty()
    val end =
        if (one?.dir == false && !location.catalog)
            previous.lastIndexOf('.').takeIf { it > 0 } ?: previous.length
        else previous.length
    var field by remember(previous) { mutableStateOf(TextFieldValue(previous, TextRange(0, end))) }
    val name = field.text
    val enabled = !busy && name.isNotBlank() && (create || one != null && name != previous)
    val focus = remember { FocusRequester() }
    LaunchedEffect(Unit) { focus.requestFocus() }
    val focusManager = LocalFocusManager.current
    fun saveName() {
        if (!enabled) return
        focusManager.clearFocus()
        when {
            create -> createFolder(name)
            location.catalog ->
                mutate {
                    api.call("categories/manage", json("tags" to listOf(previous), "name" to name))
                    if (previous in pins) save(pin = pins - previous + name)
                }
            else -> change("rename", selected, name)
        }
    }
    Column(
        Modifier.fillMaxWidth().padding(horizontal = 20.dp, vertical = 12.dp),
        verticalArrangement = Arrangement.spacedBy(18.dp),
    ) {
        OutlinedTextField(
            field,
            {
                field = it
                dialogError = ""
            },
            Modifier.fillMaxWidth().focusRequester(focus),
            singleLine = true,
            label = { Text(if (create) "폴더 이름" else "이름") },
            shape = fieldShape,
            keyboardOptions = KeyboardOptions(imeAction = ImeAction.Done),
            keyboardActions = KeyboardActions(onDone = { saveName() }),
        )
        PrimaryAction(if (create) "만들기" else "저장", enabled) { saveName() }
    }
}

@Composable
private fun Drive.ConfirmChange(title: String) {
    val group = selected
    val names = group.map { it.name }
    val target = names.singleOrNull()?.let { "‘$it’ 항목" } ?: "선택한 ${group.size}개 항목"
    val tag = location.tag
    val message =
        when (title) {
            "영구 삭제" -> "${target}을 영구 삭제할까요? 삭제 후에는 복구할 수 없습니다."
            "카테고리 해제" -> "선택한 파일에서 ‘$tag’ 카테고리만 해제합니다."
            "카테고리 삭제" -> "모든 파일에서 선택한 카테고리를 제거합니다. 파일과 메모는 유지됩니다."
            "암호화 해제" -> "Mac의 저장 폴더에서 원본 파일을 직접 열 수 있게 됩니다."
            else -> "${target}을 휴지통으로 옮길까요?"
        }
    Column(Modifier.fillMaxWidth().padding(horizontal = 20.dp)) {
        Text(
            message,
            Modifier.padding(top = 4.dp, bottom = 20.dp),
            color = Muted,
            lineHeight = 23.sp,
        )
        PrimaryAction(
            title,
            enabled = !busy && (group.isNotEmpty() || title == "암호화 해제"),
            destructive = true,
        ) {
            when (title) {
                "암호화 해제" -> detail?.let { encrypt(it, false) }
                "카테고리 해제" ->
                    mutate {
                        api.call(
                            "categories/unlink",
                            json("tag" to tag, "files" to group.map { it.ref }),
                        )
                    }
                "카테고리 삭제" ->
                    mutate {
                        api.call("categories/manage", json("tags" to names))
                        save(pin = pins - names.toSet())
                    }
                "영구 삭제" -> change("purge", group)
                "휴지통으로 이동" -> change("delete", group)
            }
        }
        TextButton({ dialog = "" }, Modifier.fillMaxWidth(), enabled = !busy) {
            Text("취소", color = Muted)
        }
    }
}

@Composable
fun Drive.FolderPicker(choose: (String) -> Unit) {
    var folder by remember { mutableStateOf("") }
    var folders by remember(folder) { mutableStateOf<List<FileItem>?>(null) }
    var loading by remember(folder) { mutableStateOf(true) }
    val picking = dialog == "검색 필터"
    LaunchedEffect(folder) {
        dialogError = ""
        try {
            folders =
                api.call(endpoint("files", "path" to folder, "folders" to 1))
                    .list()
                    .map(::item)
                    .sortedBy { it.name }
        } catch (e: Exception) {
            report(e)
        } finally {
            loading = false
        }
    }
    if (folder.isNotEmpty())
        Choice("상위 폴더", Icons.Outlined.ArrowUpward) { folder = folder.substringBeforeLast('/', "") }
    Text(
        if (folder.isEmpty()) "내 파일" else "내 파일 / $folder",
        Modifier.padding(horizontal = 20.dp, vertical = 8.dp),
        color = Muted,
    )
    RuleLine()
    if (loading) LinearProgressIndicator(Modifier.fillMaxWidth())
    else if (folders?.isEmpty() == true) Text("하위 폴더가 없습니다", Modifier.padding(20.dp), color = Muted)
    else
        key(folder) {
            LazyColumn(Modifier.heightIn(max = 300.dp)) {
                items(folders.orEmpty(), key = { it.path }) { f ->
                    val allowed = picking || selected.none { it.dir && it.path == f.path }
                    Row(
                        Modifier.fillMaxWidth()
                            .heightIn(min = 56.dp)
                            .clickable(enabled = allowed) { folder = f.path }
                            .padding(horizontal = 20.dp, vertical = 10.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        FileArtwork(f, Modifier.size(32.dp))
                        Line(
                            f.name,
                            Modifier.weight(1f).padding(horizontal = 14.dp),
                            color = if (allowed) Ink else Muted,
                        )
                        if (allowed) Icon(Icons.Outlined.ChevronRight, null, tint = Muted)
                    }
                }
            }
        }
    val sameParent = !picking && roots(selected).any { it.parent == folder }
    if (sameParent)
        Text(
            "원본이 있는 폴더입니다. 다른 폴더를 선택하세요.",
            Modifier.padding(horizontal = 20.dp),
            color = Muted,
            fontSize = 14.sp,
        )
    Box(Modifier.padding(horizontal = 20.dp, vertical = 12.dp)) {
        PrimaryAction(
            if (picking) "이 폴더 선택" else "여기로 $dialog",
            enabled = folders != null && !busy && !sameParent,
        ) {
            choose(folder)
        }
    }
}

@Composable
private fun SelectField(
    label: String,
    value: String,
    options: List<Pair<String, String>>,
    change: (String) -> Unit,
) {
    var open by remember { mutableStateOf(false) }
    Box {
        Row(
            Modifier.fillMaxWidth().heightIn(min = 54.dp).clickable(role = Role.Button) {
                open = true
            },
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Text(label, Modifier.padding(end = 14.dp), fontWeight = FontWeight.Medium)
            Box(Modifier.weight(1f), contentAlignment = Alignment.CenterEnd) {
                Line(
                    options.firstOrNull { it.first == value }?.second.orEmpty(),
                    color = Muted,
                    size = 15,
                )
            }
            Icon(Icons.Outlined.ExpandMore, null, Modifier.padding(start = 6.dp), tint = Muted)
        }
        DropdownMenu(
            expanded = open,
            onDismissRequest = { open = false },
            containerColor = Color.White,
            shape = fieldShape,
        ) {
            options.forEach { (key, name) ->
                DropdownMenuItem(
                    text = { Text(name, color = if (key == value) Blue else Ink) },
                    onClick = {
                        open = false
                        change(key)
                    },
                )
            }
        }
    }
}

@Composable
private fun DateField(label: String, date: String?, modifier: Modifier, change: (String) -> Unit) {
    var open by remember { mutableStateOf(false) }
    val context = LocalContext.current
    if (open)
        DisposableEffect(context) {
            val d = date?.let { LocalDate.parse(it) } ?: LocalDate.now()
            val picker =
                DatePickerDialog(
                    context,
                    { _, y, m, day -> change(LocalDate.of(y, m + 1, day).toString()) },
                    d.year,
                    d.monthValue - 1,
                    d.dayOfMonth,
                )
            if (date != null)
                picker.setButton(android.content.DialogInterface.BUTTON_NEUTRAL, "지우기") { _, _ ->
                    change("")
                }
            picker.setOnDismissListener { open = false }
            picker.show()
            onDispose { picker.dismiss() }
        }
    Row(
        modifier
            .heightIn(min = 52.dp)
            .border(1.dp, Rule, fieldShape)
            .clickable(role = Role.Button) { open = true }
            .padding(start = 12.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Line(
            date ?: label,
            Modifier.weight(1f),
            color = if (date == null) Muted else Ink,
            size = 14,
        )
        if (date == null)
            Icon(
                Icons.Outlined.CalendarToday,
                null,
                Modifier.padding(end = 12.dp).size(18.dp),
                tint = Muted,
            )
    }
}

private fun filterOptions(values: Map<String, String>): Map<String, String> {
    val result = values.filterValues { it.isNotBlank() }.toMutableMap()
    for (k in listOf("since", "before", "min", "max")) result.remove(k)
    fun date(key: String, days: Long) =
        result[key]?.let {
            LocalDate.parse(it)
                .plusDays(days)
                .atStartOfDay(ZoneId.systemDefault())
                .toInstant()
                .toEpochMilli()
        }
    date("from", 0)?.let {
        require(it >= 0)
        result["since"] = it.toString()
    }
    date("to", 1)?.let {
        require(it > 0)
        result["before"] = it.toString()
    }
    require((result["since"]?.toLong() ?: 0) < (result["before"]?.toLong() ?: Long.MAX_VALUE))
    val power =
        when (result["unit"]) {
            "B" -> 0
            "KB" -> 10
            "GB" -> 30
            "TB" -> 40
            else -> 20
        }
    fun bytes(value: String) =
        kotlin.math
            .ceil(value.toDouble() * (1L shl power))
            .also { require(it.isFinite() && it >= 0 && it < Long.MAX_VALUE) }
            .toLong()
    val low = result["low"]?.let(::bytes)
    val high = result["high"]?.let(::bytes)
    require(high == null || (low ?: 0L) < high)
    if (low != null) result["min"] = low.toString()
    if (high != null) result["max"] = high.toString()
    if (low == null && high == null) result.remove("unit")
    return result
}

@Composable
fun Drive.Filters() {
    val values = remember { mutableStateMapOf<String, String>().apply { putAll(location.filters) } }
    var pick by remember { mutableStateOf(false) }
    var invalid by remember { mutableStateOf("") }
    if (pick) {
        FolderPicker {
            values["path"] = it
            values["scope"] = if (it.isEmpty()) "" else "custom"
            pick = false
        }
        TextButton(
            {
                pick = false
                dialogError = ""
            },
            Modifier.fillMaxWidth(),
        ) {
            Text("필터로 돌아가기")
        }
        return
    }
    fun set(key: String, value: String) {
        values[key] = value
        invalid = ""
    }
    @Composable
    fun field(key: String, label: String, modifier: Modifier, decimal: Boolean = false) {
        OutlinedTextField(
            values[key].orEmpty(),
            { set(key, it) },
            modifier,
            singleLine = true,
            label = { Text(label) },
            shape = fieldShape,
            keyboardOptions =
                KeyboardOptions(
                    keyboardType = if (decimal) KeyboardType.Decimal else KeyboardType.Text
                ),
        )
    }
    Column(Modifier.fillMaxWidth().padding(horizontal = 20.dp)) {
        SelectField(
            "검색 위치",
            values["scope"].orEmpty(),
            listOf(
                "" to "내 파일 전체",
                "direct" to "현재 폴더",
                "tree" to "하위 폴더 포함",
                "custom" to (values["path"]?.ifEmpty { "내 파일" } ?: "폴더 선택…"),
            ),
        ) {
            if (it == "custom") pick = true
            else {
                values.remove("path")
                set("scope", it)
            }
        }
        if (location.kind in listOf("", "recent", "favorites")) {
            HorizontalDivider(color = Rule)
            SelectField(
                "유형",
                values["type"].orEmpty(),
                listOf(
                    "" to "모든 유형",
                    "folder" to "폴더",
                    "document" to "문서",
                    "image" to "이미지",
                    "audio" to "오디오",
                    "video" to "동영상",
                    "archive" to "압축 파일",
                ),
            ) {
                set("type", it)
            }
        }
        field("ext", "확장자", Modifier.fillMaxWidth().padding(top = 4.dp))
        Text("수정일", Modifier.padding(top = 18.dp, bottom = 10.dp), fontWeight = FontWeight.Medium)
        Row(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
            DateField("시작일", values["from"]?.ifEmpty { null }, Modifier.weight(1f)) {
                set("from", it)
            }
            DateField("종료일", values["to"]?.ifEmpty { null }, Modifier.weight(1f)) { set("to", it) }
        }
        SelectField(
            "파일 크기",
            values["unit"].orEmpty(),
            listOf("B" to "B", "KB" to "KB", "" to "MB", "GB" to "GB", "TB" to "TB"),
        ) {
            set("unit", it)
        }
        Row(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
            field("low", "최소 (이상)", Modifier.weight(1f), true)
            field("high", "최대 (미만)", Modifier.weight(1f), true)
        }
        if (invalid.isNotEmpty()) Text(invalid, Modifier.padding(top = 10.dp), color = Red)
        Row(
            Modifier.padding(top = 20.dp),
            horizontalArrangement = Arrangement.spacedBy(14.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            TextButton({ navigate(location.copy(filters = emptyMap(), page = 0), false) }) {
                Text("초기화", color = Muted)
            }
            Box(Modifier.weight(1f)) {
                PrimaryAction("적용") {
                    val result = runCatching { filterOptions(values) }
                    result
                        .onSuccess { navigate(location.copy(filters = it, page = 0), false) }
                        .onFailure { invalid = "수정일과 최소·최대 크기 범위를 확인하세요." }
                }
            }
        }
    }
}

@Composable
fun Drive.ApprovalPrompt(info: JSONObject) {
    val deadline = remember(info) { SystemClock.elapsedRealtime() + info.optInt("Seconds") * 1000L }
    var left by remember(info) { mutableIntStateOf(info.optInt("Seconds")) }
    LaunchedEffect(info) {
        while (left > 0) {
            delay(250)
            left = ((deadline - SystemClock.elapsedRealtime() + 999) / 1000).toInt()
        }
        request = null
        notice("요청이 만료되었습니다. 브라우저에서 다시 요청하세요.")
    }
    AlertDialog(
        onDismissRequest = { request = null },
        containerColor = Color.White,
        shape = RoundedCornerShape(20.dp),
        title = {
            Text("브라우저 연결", color = Ink, fontSize = 21.sp, fontWeight = FontWeight.SemiBold)
        },
        text = {
            Column(
                Modifier.verticalScroll(rememberScrollState()),
                verticalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                Text(api.origin, color = Muted, fontSize = 13.sp)
                HorizontalDivider(color = Rule)
                Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                    Line(info.optString("Name"), Modifier.weight(1f), bold = true)
                    Line(
                        "${left.coerceAtLeast(0)}초 남음",
                        size = 14,
                        color = if (left <= 15) Red else Muted,
                    )
                }
                Text(
                    info.optString("Code"),
                    Modifier.align(Alignment.CenterHorizontally).padding(vertical = 4.dp),
                    color = Blue,
                    fontWeight = FontWeight.Bold,
                    fontFamily = FontFamily.Monospace,
                    fontSize = 33.sp,
                    letterSpacing = 4.sp,
                )
                HorizontalDivider(color = Rule)
                Text(
                    if (info.optBoolean("Remember")) "이 브라우저를 계속 허용" else "이번 세션만 허용",
                    color = Ink,
                    fontWeight = FontWeight.SemiBold,
                )
                Text(
                    "승인하면 모든 파일을 보고 변경할 수 있습니다. 직접 연 브라우저와 번호가 일치할 때만 승인하세요.",
                    color = Muted,
                    lineHeight = 21.sp,
                    fontSize = 14.sp,
                )
            }
        },
        confirmButton = {
            Button({ decide(info, "approve") }, shape = fieldShape, enabled = left > 0) {
                Text("승인")
            }
        },
        dismissButton = {
            Row {
                TextButton({ request = null }) { Text("취소", color = Muted) }
                TextButton({ decide(info, "deny") }, enabled = left > 0) { Text("거절", color = Red) }
            }
        },
    )
}
