package org.minicloud.android

import android.graphics.Bitmap
import android.graphics.ImageDecoder
import android.graphics.Paint
import android.graphics.Typeface
import android.util.LruCache
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.Image
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.Label
import androidx.compose.material.icons.outlined.*
import androidx.compose.material3.Icon
import androidx.compose.runtime.*
import androidx.compose.ui.*
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.*
import androidx.compose.ui.graphics.*
import androidx.compose.ui.graphics.drawscope.*
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.unit.dp
import java.nio.ByteBuffer
import kotlinx.coroutines.*
import kotlinx.coroutines.sync.Semaphore
import kotlinx.coroutines.sync.withPermit

// ImageDecoder applies the photo's orientation before it is displayed.
fun decodeImage(data: ByteArray, edge: Int): Bitmap =
    ImageDecoder.decodeBitmap(ImageDecoder.createSource(ByteBuffer.wrap(data))) { decoder, info, _
        ->
        val longest = maxOf(info.size.width, info.size.height)
        if (longest > edge) {
            fun scaled(value: Int) = (value * edge.toLong() / longest).toInt().coerceAtLeast(1)
            decoder.setTargetSize(scaled(info.size.width), scaled(info.size.height))
        }
        decoder.allocator = ImageDecoder.ALLOCATOR_SOFTWARE
    }

// Owned by one signed-in Drive. Decoded previews are never shared across hosts or written to disk.
class Thumbnails {
    private val slots = Semaphore(2)
    private val memory =
        object : LruCache<String, Bitmap>(12 * 1024 * 1024) {
            override fun sizeOf(key: String, value: Bitmap) = value.allocationByteCount
        }

    suspend fun load(api: Client, file: FileItem): Bitmap =
        slots.withPermit {
            memory.get(file.version)
                ?: withContext(Dispatchers.IO) {
                    val data = api.exchange(file.url("preview"), limit = MAX_BYTES).data
                    ensureActive()
                    decodeImage(data, 480).also { memory.put(file.version, it) }
                }
        }

    companion object {
        const val MAX_BYTES = 2 * 1024 * 1024
        val formats = setOf("jpg", "jpeg", "webp", "png", "bmp", "heic", "gif", "avif")
    }
}

@Composable
fun Drive.PreviewIcon(f: FileItem, large: Boolean) {
    val side = if (large) 76.dp else 40.dp
    if (
        f.dir ||
            f.deleted ||
            f.count >= 0 ||
            f.size !in 1L..Thumbnails.MAX_BYTES.toLong() ||
            f.extension !in Thumbnails.formats
    ) {
        FileArtwork(f, Modifier.size(side))
        return
    }
    val bitmap by
        produceState<Bitmap?>(null, f.version) {
            value = null
            try {
                value = thumbnails.load(api, f)
            } catch (e: Exception) {
                if (e is CancellationException || e is Expired) report(e)
                // Unsupported codecs and temporary read errors fall back to a file icon.
            }
        }
    val image = bitmap
    if (image == null) FileArtwork(f, Modifier.size(side))
    else
        Image(
            image.asImageBitmap(),
            null,
            if (large) Modifier.fillMaxSize()
            else Modifier.size(side).clip(RoundedCornerShape(7.dp)),
            contentScale = ContentScale.Crop,
        )
}

private data class Paper(val label: String, val color: Color)

private fun document(ext: String): Paper =
    when (ext) {
        "doc",
        "docx",
        "odt" -> Paper("DOC", Color(0xff306bd7))
        "xls",
        "xlsx",
        "csv",
        "numbers",
        "ods" -> Paper(if (ext == "csv") "CSV" else "XLS", Color(0xff12955e))
        "ppt",
        "pptx",
        "key" -> Paper("PPT", Color(0xffe36c35))
        "pdf" -> Paper("PDF", Color(0xffed4649))
        "hwp",
        "hwpx" -> Paper("HWP", Color(0xff008dcd))
        "zip",
        "7z",
        "tar",
        "gz",
        "rar" -> Paper("ZIP", Color(0xffbc8625))
        "mp4",
        "webm",
        "mov",
        "avi",
        "mkv",
        "m4v" -> Paper("", Color(0xff8655d6))
        "wav",
        "mp3",
        "m4a",
        "flac",
        "aac",
        "ogg" -> Paper("", Color(0xffde5288))
        in Thumbnails.formats -> Paper("", Color(0xff149f93))
        else ->
            Paper(
                ext.uppercase().takeIf { it.matches(Regex("[A-Z0-9]{1,4}")) }.orEmpty(),
                Color(0xff6b7a91),
            )
    }

@Composable
fun FileArtwork(f: FileItem, modifier: Modifier) {
    val paper = remember(f.extension) { document(f.extension) }
    val paint = remember {
        Paint(Paint.ANTI_ALIAS_FLAG).apply {
            typeface = Typeface.create("sans-serif", Typeface.BOLD)
            textAlign = Paint.Align.CENTER
            color = android.graphics.Color.WHITE
        }
    }
    Box(modifier, contentAlignment = Alignment.Center) {
        if (f.count >= 0) {
            Icon(Icons.AutoMirrored.Outlined.Label, null, Modifier.fillMaxSize(.8f), Blue)
            return@Box
        }
        Canvas(Modifier.fillMaxSize()) {
            val factor = size.minDimension / 40f
            translate((size.width - size.minDimension) / 2, (size.height - size.minDimension) / 2) {
                scale(factor, Offset.Zero) { if (f.dir) drawFolder() else drawPaper(paper, paint) }
            }
        }
        if (!f.dir && paper.label.isEmpty()) {
            val symbol =
                when (f.extension) {
                    in Thumbnails.formats -> Icons.Outlined.Image
                    "mp4",
                    "webm",
                    "mov",
                    "avi",
                    "mkv",
                    "m4v" -> Icons.Outlined.PlayCircleFilled
                    "wav",
                    "mp3",
                    "m4a",
                    "flac",
                    "aac",
                    "ogg" -> Icons.Outlined.MusicNote
                    else -> Icons.Outlined.Description
                }
            Icon(symbol, null, Modifier.fillMaxSize(.48f).offset(y = 1.dp), tint = paper.color)
        }
    }
}

private fun DrawScope.drawFolder() {
    val tab =
        Path().apply {
            moveTo(1f, 10f)
            quadraticTo(1f, 6f, 5f, 6f)
            lineTo(14.1f, 6f)
            cubicTo(17.3f, 6f, 17.6f, 10f, 21f, 10f)
            lineTo(35f, 10f)
            quadraticTo(39f, 10f, 39f, 14f)
            lineTo(39f, 30f)
            quadraticTo(39f, 34f, 35f, 34f)
            lineTo(5f, 34f)
            quadraticTo(1f, 34f, 1f, 30f)
            close()
        }
    drawPath(tab, Color(0xff337cf0))
    drawRoundRect(Color(0xffd6ebff), Offset(4f, 12.3f), Size(32f, 16f), CornerRadius(1.9f))
    drawRoundRect(
        Brush.verticalGradient(listOf(Color(0xff7bc6ff), Color(0xff4095fa)), 14f, 35f),
        Offset(1f, 14f),
        Size(38f, 21f),
        CornerRadius(3.6f),
    )
}

private fun DrawScope.drawPaper(paper: Paper, paint: Paint) {
    val c = paper.color
    val page =
        Path().apply {
            moveTo(10f, 2f)
            lineTo(24f, 2f)
            lineTo(34f, 12f)
            lineTo(34f, 34f)
            quadraticTo(34f, 38f, 30f, 38f)
            lineTo(10f, 38f)
            quadraticTo(6f, 38f, 6f, 34f)
            lineTo(6f, 6f)
            quadraticTo(6f, 2f, 10f, 2f)
        }
    drawPath(page, lerp(Color.White, c, .17f))
    drawPath(
        Path().apply {
            moveTo(24f, 2f)
            lineTo(24f, 9f)
            quadraticTo(24f, 12f, 27f, 12f)
            lineTo(34f, 12f)
            close()
        },
        lerp(Color.White, c, .55f),
    )
    if (paper.label.isNotEmpty()) {
        drawRoundRect(c, Offset(3f, 19f), Size(28f, 14f), CornerRadius(2.4f))
        paint.textSize = if (paper.label.length > 3) 8.5f else 10.2f
        drawContext.canvas.nativeCanvas.drawText(
            paper.label,
            17f,
            26f - (paint.descent() + paint.ascent()) / 2,
            paint,
        )
    }
}
