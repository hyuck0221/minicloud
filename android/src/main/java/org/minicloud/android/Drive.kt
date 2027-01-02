package org.minicloud.android

import android.text.format.Formatter
import androidx.compose.foundation.lazy.grid.LazyGridState
import androidx.compose.material3.SnackbarHostState
import androidx.compose.runtime.*
import java.time.*
import java.time.format.DateTimeFormatter
import kotlinx.coroutines.*
import org.json.*

data class FileItem(
    val path: String,
    val name: String,
    val version: String,
    val dir: Boolean,
    val size: Long,
    val time: Long,
    val encrypted: Boolean?,
    val warning: Boolean,
    val deleted: Boolean,
    val count: Int = -1,
) {
    val id
        get() = version.substringBefore('-')

    val extension
        get() = name.substringAfterLast('.', "").lowercase()

    val date
        get() =
            Instant.ofEpochMilli(time)
                .atZone(ZoneId.systemDefault())
                .format(DateTimeFormatter.ofPattern("yyyy.MM.dd  HH:mm"))

    val parent
        get() = path.substringBeforeLast('/', "")

    val ref
        get() = json("Path" to path, "Version" to version)

    fun url(route: String) = endpoint(route, "path" to path, "v" to version)
}

fun item(o: JSONObject) =
    FileItem(
        o.optString("Path", o.getString("Name")),
        o.getString("Name"),
        o.optString("Version"),
        o.optBoolean("Dir"),
        o.optLong("Size"),
        o.optLong("Deleted").takeIf { it > 0 } ?: o.optLong("Modified"),
        if (o.isNull("Encrypted")) null else o.getBoolean("Encrypted"),
        o.optBoolean("EncryptionWarning"),
        o.optLong("Deleted") > 0,
        o.optInt("Count", -1),
    )

data class Location(
    val kind: String = "",
    val path: String = "",
    val tag: String = "",
    val query: String = "",
    val filters: Map<String, String> = emptyMap(),
    val sort: String = "Name",
    val desc: Boolean = false,
    val page: Int = 0,
) {
    val catalog
        get() = kind == "categories" && tag.isEmpty()

    val browsing
        get() = kind.isEmpty() && query.isBlank() && filters.isEmpty()

    fun url(): String {
        val q = query.trim()
        if (kind == "trash") return endpoint("trash", "q" to q)
        if (kind == "categories")
            return endpoint(
                "categories",
                "tag" to tag,
                "summary" to if (catalog) 1 else 0,
                "q" to q,
            )
        val options =
            mutableMapOf<String, Any>(
                "q" to q,
                "page" to page,
                "sort" to sort,
                "desc" to if (desc) 1 else 0,
            )
        options.putAll(filters.filterKeys { it !in setOf("low", "high", "unit", "from", "to") })
        if (browsing) options.putAll(mapOf("browse" to 1, "scope" to "direct"))
        if ("scope" in options) options.putIfAbsent("path", path)
        if (kind == "recent" && q.isEmpty() && filters.isEmpty()) options["recent"] = 1
        if (kind in listOf("image", "document", "audio", "video")) options["type"] = kind
        return endpoint("search", *options.toList().toTypedArray())
    }
}

class Drive(val activity: MainActivity, val api: Client, val scope: CoroutineScope) {
    var location by mutableStateOf(Location())

    private data class Visit(val location: Location, val scroll: LazyGridState)

    private val history = mutableStateListOf<Visit>()
    val hasParent
        get() = history.isNotEmpty()

    var scroll by mutableStateOf(LazyGridState())
        private set

    var files by mutableStateOf(listOf<FileItem>())
    var selected by mutableStateOf(setOf<FileItem>())
    var detail by mutableStateOf<FileItem?>(null)
    var choosing by mutableStateOf(false)
    var grid by mutableStateOf(activity.prefs.getBoolean("grid", false))
    val thumbnails = Thumbnails()
    private var singleAction = false

    fun actionsFor(f: FileItem, sheetTitle: String = "작업") {
        singleAction = true
        selected = setOf(f)
        dialog = sheetTitle
    }

    fun endSelection() {
        choosing = false
        selected = emptySet()
    }

    fun switchView() {
        grid = !grid
        activity.prefs.edit().putBoolean("grid", grid).apply()
    }

    var dialogError by mutableStateOf("")
    private var sheet by mutableStateOf(if (activity.restartVersion == null) "" else "설정")
    var dialog: String
        get() = sheet
        set(value) {
            if (value.isEmpty() && singleAction) {
                singleAction = false
                selected = emptySet()
            }
            sheet = value
            dialogError = ""
        }

    var busy by mutableStateOf(false)
    var failure by mutableStateOf("")
    var loading by mutableStateOf(true)
    var total by mutableIntStateOf(0)
    var storage by mutableStateOf("")
    var usage by mutableFloatStateOf(0f)
    var stars by mutableStateOf(setOf<String>())
    var pins by mutableStateOf(setOf<String>())
    private var storageKey = ""
    var revision by mutableIntStateOf(0)
    val messages = SnackbarHostState()
    val transfers = mutableStateListOf<Transfer>()
    internal val updates = Updates(activity, scope, this)

    fun size(n: Long) = Formatter.formatShortFileSize(activity, n)

    fun notice(message: String) {
        scope.launch {
            messages.currentSnackbarData?.dismiss()
            messages.showSnackbar(message)
        }
    }

    fun report(e: Exception) {
        if (e is CancellationException) throw e
        if (e is Expired) activity.sessionEnded(api)
        else if (dialog.isNotEmpty()) dialogError = e.explain() else notice(e.explain())
    }

    fun run(task: suspend () -> Unit) {
        if (busy) return
        busy = true
        scope.launch {
            try {
                task()
            } catch (e: Exception) {
                report(e)
            } finally {
                busy = false
            }
        }
    }

    fun navigate(next: Location, remember: Boolean = true) {
        if (remember && location != next) history.add(Visit(location, scroll))
        createdFolder = null
        scroll = LazyGridState()
        location = next
        files = emptyList()
        total = 0
        loading = true
        failure = ""
        endSelection()
        detail = null
        dialog = ""
        revision++
    }

    fun back() {
        when {
            dialog.isNotEmpty() -> dialog = ""
            choosing -> endSelection()
            detail != null -> detail = null
            location.query.isNotEmpty() || location.filters.isNotEmpty() ->
                navigate(location.copy(query = "", filters = emptyMap(), page = 0), false)
            hasParent -> {
                val previous = history.removeAt(history.lastIndex)
                navigate(previous.location, false)
                scroll = previous.scroll
            }
            else -> navigate(Location(), false)
        }
    }

    fun root(kind: String) {
        history.clear()
        navigate(
            Location(
                kind,
                sort = if (kind == "recent") "Modified" else "Name",
                desc = kind == "recent",
            ),
            false,
        )
    }

    fun mark(f: FileItem) {
        choosing = true
        selected = if (f in selected) selected - f else selected + f
        detail = null
    }

    fun open(f: FileItem) {
        when {
            choosing -> mark(f)
            location.kind == "trash" || f.deleted -> actionsFor(f)
            location.catalog -> navigate(Location("categories", tag = f.name))
            f.dir -> navigate(Location(path = f.path))
            else -> detail = f
        }
    }

    fun save(star: Set<String> = stars, pin: Set<String> = pins) {
        stars = star
        pins = pin
        activity.prefs
            .edit()
            .putStringSet("stars:$storageKey", stars)
            .putStringSet("pins:$storageKey", pins)
            .apply()
        if (location.kind == "favorites" || location.catalog) revision++
    }

    fun toggle(f: FileItem) {
        if (f.count >= 0) save(pin = if (f.name in pins) pins - f.name else pins + f.name)
        else save(if (f.id in stars) stars - f.id else stars + f.id)
    }

    // The initial change event, a pull gesture and a periodic refresh can overlap.
    private var refreshSequence = 0L
    private var createdFolder: String? = null

    suspend fun refresh() {
        val requestId = ++refreshSequence
        val loc = location
        fun current() = requestId == refreshSequence && loc == location
        try {
            val volume = api.call("storage")
            if (!current()) return
            val key = api.origin + "/" + volume.headers["X-Storage-ID"]
            if (storageKey != key) {
                storageKey = key
                stars = activity.prefs.getStringSet("stars:$key", emptySet())!!.toSet()
                pins = activity.prefs.getStringSet("pins:$key", emptySet())!!.toSet()
            }
            val v = volume.obj()
            val free = v.getLong("Free")
            val capacity = v.getLong("Total")
            usage = 1f - free.toFloat() / capacity.coerceAtLeast(1)
            storage = "${size(free)} 사용 가능 · 전체 ${size(capacity)}"
            val result =
                api.call(loc.url(), if (loc.kind == "favorites") JSONArray(stars) else null)
            val page = if (loc.kind == "trash") null else result.obj()
            val rows =
                when {
                    page == null -> result.list()
                    loc.catalog ->
                        page
                            .optJSONArray("Categories")
                            ?.objects()
                            .orEmpty()
                            .filter { it.getString("Name").contains(loc.query, true) }
                            .sortedByDescending { it.getString("Name") in pins }
                    else -> page.optJSONArray("Files")?.objects().orEmpty()
                }
            if (!current()) return
            files = rows.map(::item)
            createdFolder?.let { folder ->
                // A name-sorted insertion can otherwise remain just above the visible rows.
                val index = files.indexOfFirst { it.dir && it.name == folder }
                if (index >= 0) scroll.requestScrollToItem(index)
                createdFolder = null
            }
            total = page?.optInt("Total", files.size) ?: files.size
            if (loc.page > 0 && page?.optInt("Page", loc.page) != loc.page)
                location = loc.copy(page = page!!.getInt("Page"))
            if (dialog.isEmpty()) selected = selected.intersect(files.toSet())
            failure = ""
            loading = false
        } catch (e: Exception) {
            if (e is CancellationException || e is Expired) report(e)
            else if (current()) {
                failure = e.explain()
                loading = false
            }
        }
    }

    fun createFolder(name: String) =
        mutate("폴더를 만들었습니다.") {
            api.call(endpoint("folder", "path" to location.path, "name" to name), "")
            createdFolder = name
        }

    fun mutate(message: String = "변경사항을 저장했습니다.", task: suspend () -> Unit) = run {
        task()
        dialog = ""
        endSelection()
        detail = null
        revision++
        notice(message)
    }

    fun roots(list: Collection<FileItem>) =
        list.filter { f -> list.none { it.dir && f.path.startsWith(it.path + "/") } }

    fun change(
        action: String,
        items: Collection<FileItem>,
        name: String = "",
        dest: String = "",
        text: String? = null,
    ) = mutate {
        val list = if (action in listOf("restore", "purge")) items.toList() else roots(items)
        val response =
            api.call(
                "change",
                json(
                    "action" to action,
                    "files" to list.map { it.ref },
                    "dest" to dest,
                    "name" to name,
                    "text" to text,
                ),
            )
        response.headers["X-File-Version"]?.let { preserve(list.first(), it) }
    }

    fun preserve(f: FileItem, version: String) {
        if (f.id in stars) save(stars - f.id + version.substringBefore('-'))
    }

    var request by mutableStateOf<JSONObject?>(null)

    fun scan(raw: String) {
        dialog = ""
        if (!Regex("minicloud:v1:[A-Z2-7]{26}").matches(raw)) {
            notice("minicloud 로그인 QR을 확인하세요.")
            return
        }
        val id = raw.substringAfterLast(':')
        run {
            val info =
                api.call("device/qr", json("Action" to "inspect", "ID" to id)).obj().put("ID", id)
            if (activity.client === api) {
                check(
                    info.getString("Code").matches(Regex("[0-9]{6}")) &&
                        info.getInt("Seconds") in 1..120
                ) {
                    "요청이 만료되었습니다."
                }
                request = info
            }
        }
    }

    fun decide(info: JSONObject, action: String) {
        if (request !== info) return
        request = null
        api.approval?.sign(
            info,
            action,
            { signed ->
                if (activity.client === api)
                    run {
                        api.call("device/qr", signed)
                        notice(if (action == "approve") "브라우저 연결을 승인했습니다." else "요청을 거절했습니다.")
                    }
            },
            ::notice,
        )
    }
}
