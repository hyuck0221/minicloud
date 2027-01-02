package org.minicloud.android

import android.content.ContentValues
import android.net.Uri
import android.provider.MediaStore
import android.provider.OpenableColumns
import androidx.compose.runtime.*
import java.io.*
import kotlinx.coroutines.*
import kotlinx.coroutines.sync.*
import org.json.JSONArray

class Transfer(var name: String) {
    var label by mutableStateOf("대기 중")
    var progress by mutableFloatStateOf(0f)
    var done by mutableStateOf(false)
    lateinit var job: Job
}

// Keep registration and streaming in the same FIFO order, but never queue a
// registration behind a long transfer or a ticket behind a long download.
private val registration = Mutex()
private val uploads = Mutex()
private val downloads = Mutex()

private fun Drive.transfer(
    name: String,
    serial: Mutex,
    abort: (suspend () -> Unit)? = null,
    task: suspend Transfer.() -> Unit,
) {
    if (updates.installing) {
        notice("업데이트가 끝나면 전송을 다시 시도하세요.")
        return
    }
    val t = Transfer(name)
    transfers.add(0, t)
    t.job =
        scope.launch(start = CoroutineStart.UNDISPATCHED) {
            var completed = false
            try {
                serial.withLock { t.task() }
                completed = true
                t.progress = 1f
                t.label = "완료"
                revision++
                notice("${t.name} 전송 완료")
            } catch (e: CancellationException) {
                t.label = "중지됨"
            } catch (e: Exception) {
                t.label = e.explain()
                report(e)
            } finally {
                if (!completed && abort != null)
                    withContext(NonCancellable) { runCatching { abort() } }
                t.done = true
            }
        }
}

private data class Upload(val name: String, val size: Long, var id: String = "")

private suspend fun Drive.register(uris: List<Uri>, path: String): List<Result<Upload>> {
    val resolver = activity.contentResolver
    val fields = arrayOf(OpenableColumns.DISPLAY_NAME, OpenableColumns.SIZE)
    val files = withContext(Dispatchers.IO) {
        uris.map { uri ->
            ensureActive()
            runCatching {
                resolver.query(uri, fields, null, null, null)?.use {
                    check(it.moveToFirst() && !it.isNull(1) && it.getLong(1) >= 0) {
                        "파일 크기를 확인할 수 없습니다."
                    }
                    Upload(it.getString(0), it.getLong(1))
                } ?: error("파일을 열 수 없습니다.")
            }
        }
    }
    val valid = files.mapNotNull { it.getOrNull() }
    if (valid.isNotEmpty()) {
        val specs = valid.map { json("Path" to path, "Name" to it.name, "Size" to it.size) }
        val ids = JSONArray(api.call("queue", JSONArray(specs)).text())
        valid.forEachIndexed { index, file -> file.id = ids.getString(index) }
    }
    return files
}

// Register a selection as one batch so even a Mac-initiated update sees the
// remaining files while Android is streaming the first one.
fun Drive.upload(selection: List<Uri>, path: String) {
    if (updates.installing) {
        notice("업데이트가 끝나면 전송을 다시 시도하세요.")
        return
    }
    val uris = selection.filter { it.scheme == "content" }
    if (uris.isEmpty()) return
    val resolver = activity.contentResolver
    val batch =
        scope.async(start = CoroutineStart.UNDISPATCHED) {
            runCatching { registration.withLock { register(uris, path) } }
        }
    uris.forEachIndexed { index, uri ->
        suspend fun ticket() = batch.await().getOrThrow()[index].getOrThrow()
        transfer("업로드", uploads, abort = { api.call("cancel?id=${ticket().id}", "") }) {
            val (title, size, id) = ticket()
            name = title
            while (api.call("turn?id=$id").status == 202) delay(350)
            withContext(Dispatchers.IO) {
                checkNotNull(resolver.openInputStream(uri)).use { input ->
                    var offset = 0L
                    do {
                        ensureActive()
                        val bytes = input.readBounded(1024 * 1024)
                        val end = offset + bytes.size
                        check(end <= size && (end == size || bytes.isNotEmpty())) {
                            "원본 크기가 달라졌습니다."
                        }
                        val status = api.call("upload?id=$id&offset=$offset", bytes).status
                        check(status == if (end == size) 201 else 202) { "전송 순서를 확인하세요." }
                        offset = end
                        progress = end.toFloat() / size.coerceAtLeast(1)
                        label = "업로드 중 · ${(progress*100).toInt()}%"
                    } while (offset < size)
                }
            }
        }
    }
}

fun Drive.download(items: Collection<FileItem>) {
    val files = roots(items)
    val single = files.size == 1 && !files.first().dir
    val path =
        if (single) endpoint("download", "path" to files.first().path)
        else endpoint("archive", *files.map { "item" to it.path }.toTypedArray())
    transfer(if (single) files.first().name else "minicloud.zip", downloads) {
        label = "다운로드 중"
        val resolver = activity.contentResolver
        withContext(Dispatchers.IO) {
            val values =
                ContentValues().apply {
                    put(MediaStore.Downloads.DISPLAY_NAME, name)
                    put(MediaStore.Downloads.IS_PENDING, 1)
                }
            val uri =
                checkNotNull(resolver.insert(MediaStore.Downloads.EXTERNAL_CONTENT_URI, values))
            try {
                val context = currentCoroutineContext()
                checkNotNull(resolver.openOutputStream(uri)).use { out ->
                    api.exchange(
                        path,
                        sink =
                            object : OutputStream() {
                                var written = 0L

                                override fun write(b: Int) = out.write(b)

                                override fun write(bytes: ByteArray, off: Int, len: Int) {
                                    context.ensureActive()
                                    out.write(bytes, off, len)
                                    written += len
                                    if (single)
                                        progress =
                                            (written.toFloat() /
                                                    files.first().size.coerceAtLeast(1))
                                                .coerceAtMost(1f)
                                }
                            },
                    )
                }
                ensureActive()
                values.clear()
                values.put(MediaStore.Downloads.IS_PENDING, 0)
                check(resolver.update(uri, values, null, null) == 1)
            } catch (e: Exception) {
                resolver.delete(uri, null, null)
                throw e
            }
        }
    }
    notice("다운로드 폴더에 저장 중입니다.")
}
