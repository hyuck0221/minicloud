package org.minicloud.android

import androidx.compose.foundation.*
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.shape.*
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.*
import androidx.compose.material.icons.filled.CheckCircle
import androidx.compose.material.icons.filled.Star
import androidx.compose.material.icons.outlined.*
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.*
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.semantics.*
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.*
import java.time.*
import java.time.format.DateTimeFormatter
import java.util.Locale
import kotlinx.coroutines.*

private val todayFormat = DateTimeFormatter.ofPattern("오늘 a h:mm", Locale.KOREAN)
private val dateFormat = DateTimeFormatter.ofPattern("yyyy. M. d.", Locale.KOREAN)

private fun FileItem.modified(): String {
    if (count >= 0) return "${count}개 항목"
    if (time <= 0) return ""
    val at = Instant.ofEpochMilli(time).atZone(ZoneId.systemDefault())
    return at.format(if (at.toLocalDate() == LocalDate.now()) todayFormat else dateFormat)
}

@Composable
private fun Drive.EntryTitle(f: FileItem, compact: Boolean) {
    Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
        Text(
            f.name,
            Modifier.weight(1f, fill = false),
            color = Ink,
            fontSize = if (compact) 14.sp else 16.sp,
            fontWeight = FontWeight.Medium,
            lineHeight = if (compact) 20.sp else 22.sp,
            letterSpacing = (-.25).sp,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
        )
        val mark = Modifier.padding(start = 5.dp).size(15.dp)
        if (f.count >= 0 && f.name in pins) Icon(Icons.Outlined.PushPin, "고정", mark, Blue)
        if (f.count < 0 && f.id in stars) Icon(Icons.Filled.Star, "즐겨찾기", mark, Color(0xffe7980b))
        if (f.warning) Icon(Icons.Outlined.WarningAmber, "암호화 상태 확인 필요", mark, Red)
        else if (f.encrypted == true) Icon(Icons.Outlined.Lock, "암호화됨", mark, Muted)
    }
}

@Composable
private fun Drive.EntryAction(f: FileItem, marked: Boolean) {
    if (choosing)
        Tool(
            if (marked) Icons.Filled.CheckCircle else Icons.Outlined.RadioButtonUnchecked,
            if (marked) "선택 해제" else "선택",
            if (marked) Blue else Muted,
        ) {
            mark(f)
        }
    else Tool(Icons.Outlined.MoreVert, "${f.name} 작업", Muted) { actionsFor(f) }
}

@Composable
fun Drive.FileEntry(f: FileItem, grid: Boolean, expanded: Boolean) {
    val marked = choosing && f in selected
    val active = marked || detail == f
    val target =
        Modifier.fillMaxWidth()
            .semantics { if (choosing) selected = marked }
            .background(if (active) Pale else Color.Transparent)
            .combinedClickable(
                onClick = { open(f) },
                onLongClickLabel = "항목 선택",
                onLongClick = { mark(f) },
            )
    val bytes = if (f.dir || f.count >= 0) "" else size(f.size)
    val path = if (!location.browsing && f.parent.isNotEmpty() && !f.deleted) f.parent else ""
    val status = if (f.deleted) "삭제됨" else path
    if (grid) {
        Column(Modifier.clip(RoundedCornerShape(12.dp)).then(target)) {
            Box(
                Modifier.fillMaxWidth()
                    .aspectRatio(1.52f)
                    .clip(RoundedCornerShape(12.dp))
                    .background(Mist),
                contentAlignment = Alignment.Center,
            ) {
                PreviewIcon(f, true)
            }
            Row(Modifier.padding(start = 6.dp), verticalAlignment = Alignment.CenterVertically) {
                Box(Modifier.weight(1f)) { EntryTitle(f, true) }
                EntryAction(f, marked)
            }
        }
    } else {
        Row(
            target
                .heightIn(min = if (expanded) 64.dp else 72.dp)
                .padding(start = 20.dp, end = 6.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            PreviewIcon(f, false)
            Column(
                Modifier.weight(1f).padding(start = 14.dp, end = 8.dp, top = 9.dp, bottom = 9.dp),
                verticalArrangement = Arrangement.spacedBy(3.dp),
            ) {
                EntryTitle(f, false)
                val subtitle =
                    if (expanded) status
                    else
                        listOf(f.modified(), bytes, status)
                            .filter { it.isNotBlank() }
                            .joinToString("  ·  ")
                if (subtitle.isNotEmpty()) Line(subtitle, color = Muted, size = 13)
            }
            if (expanded) {
                Line(f.modified(), Modifier.width(144.dp), color = Muted, size = 14)
                Line(bytes, Modifier.width(96.dp), color = Muted, size = 14)
            }
            EntryAction(f, marked)
        }
    }
}

@Composable
fun Drive.EmptyFolder(modifier: Modifier) {
    val loc = location
    val searching = loc.query.isNotBlank() || loc.filters.isNotEmpty()
    val title =
        when {
            searching -> "검색 결과가 없습니다"
            loc.catalog -> "아직 카테고리가 없습니다"
            loc.kind == "trash" -> "휴지통이 비어 있습니다"
            loc.kind == "favorites" -> "즐겨찾기가 비어 있습니다"
            loc.kind == "recent" -> "최근 파일이 없습니다"
            loc.browsing -> if (loc.path.isEmpty()) "아직 파일이 없습니다" else "빈 폴더입니다"
            else -> "파일이 없습니다"
        }
    val help =
        when {
            searching -> "검색어나 필터를 바꿔 보세요."
            loc.catalog -> "파일 메뉴에서 카테고리를 추가할 수 있습니다."
            loc.kind == "favorites" -> "파일 메뉴에서 별표를 눌러 추가하세요."
            loc.browsing -> "아래 버튼으로 파일을 올리거나 폴더를 만드세요."
            else -> ""
        }
    Column(
        modifier.padding(12.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        val icon =
            if (searching) Icons.Outlined.SearchOff else sections.first { it.id == loc.kind }.icon
        Icon(icon, null, Modifier.size(54.dp), Color(0xffafb7c4))
        Line(title, bold = true, size = 17)
        if (help.isNotEmpty())
            Text(
                help,
                color = Muted,
                fontSize = 14.sp,
                textAlign = androidx.compose.ui.text.style.TextAlign.Center,
            )
    }
}
