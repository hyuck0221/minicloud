package org.minicloud.android

import android.Manifest
import android.content.Intent
import android.content.pm.PackageManager
import android.net.Uri
import android.provider.Settings
import androidx.activity.compose.*
import androidx.activity.result.contract.ActivityResultContracts
import androidx.camera.core.*
import androidx.camera.lifecycle.ProcessCameraProvider
import androidx.camera.view.PreviewView
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.*
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.*
import androidx.compose.ui.geometry.*
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.drawscope.rotate
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.*
import androidx.compose.ui.viewinterop.AndroidView
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LifecycleEventEffect
import com.google.zxing.*
import com.google.zxing.common.HybridBinarizer
import com.google.zxing.qrcode.QRCodeReader
import java.util.concurrent.Executors
import java.util.concurrent.atomic.AtomicBoolean

private fun readCode(image: ImageProxy): String? {
    val plane = image.planes.first()
    val bytes = ByteArray(plane.buffer.remaining())
    plane.buffer.get(bytes)
    val source =
        PlanarYUVLuminanceSource(
            bytes,
            plane.rowStride,
            image.height,
            0,
            0,
            image.width,
            image.height,
            false,
        )
    return try {
        QRCodeReader().decode(BinaryBitmap(HybridBinarizer(source))).text
    } catch (_: ReaderException) {
        null
    }
}

@Composable
fun Scanner(activity: MainActivity, close: () -> Unit, scanned: (String) -> Unit) {
    fun hasPermission() =
        activity.checkSelfPermission(Manifest.permission.CAMERA) ==
            PackageManager.PERMISSION_GRANTED
    var allowed by remember { mutableStateOf(hasPermission()) }
    var failure by remember { mutableStateOf("") }
    var waiting by remember { mutableStateOf(true) }
    val permission =
        rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) {
            allowed = it
            failure = if (it) "" else "Android 설정에서 minicloud의 카메라 권한을 허용해 주세요."
        }
    LaunchedEffect(Unit) { if (!allowed) permission.launch(Manifest.permission.CAMERA) }
    LifecycleEventEffect(Lifecycle.Event.ON_RESUME) {
        if (hasPermission() != allowed) {
            allowed = hasPermission()
            failure = if (allowed) "" else "Android 설정에서 minicloud의 카메라 권한을 허용해 주세요."
        }
    }
    BackHandler(onBack = close)
    Box(Modifier.fillMaxSize().background(Color(0xff10131a)), contentAlignment = Alignment.Center) {
        if (allowed && failure.isEmpty()) {
            val view = remember {
                PreviewView(activity).apply {
                    implementationMode = PreviewView.ImplementationMode.COMPATIBLE
                }
            }
            AndroidView({ view }, Modifier.fillMaxSize())
            DisposableEffect(view) {
                val stream =
                    androidx.lifecycle.Observer<PreviewView.StreamState> {
                        waiting = it != PreviewView.StreamState.STREAMING
                    }
                view.previewStreamState.observe(activity, stream)
                val executor = Executors.newSingleThreadExecutor()
                val finished = AtomicBoolean(false)
                val provider = ProcessCameraProvider.getInstance(activity)
                val preview =
                    Preview.Builder().build().also { it.surfaceProvider = view.surfaceProvider }
                val analyzer =
                    ImageAnalysis.Builder()
                        .setBackpressureStrategy(ImageAnalysis.STRATEGY_KEEP_ONLY_LATEST)
                        .build()
                analyzer.setAnalyzer(executor) { image ->
                    try {
                        val value = runCatching { readCode(image) }.getOrNull()
                        if (value != null && finished.compareAndSet(false, true))
                            activity.mainExecutor.execute {
                                if (!executor.isShutdown) scanned(value)
                            }
                    } finally {
                        image.close()
                    }
                }
                var camera: ProcessCameraProvider? = null
                var states: androidx.lifecycle.LiveData<CameraState>? = null
                val observer =
                    androidx.lifecycle.Observer<CameraState> {
                        if (!finished.get() && it.error != null)
                            failure = "카메라를 사용할 수 없습니다. 다른 앱을 닫고 다시 시도하세요."
                    }
                provider.addListener(
                    {
                        if (!finished.get())
                            try {
                                val p = provider.get()
                                camera = p
                                val lens =
                                    if (p.hasCamera(CameraSelector.DEFAULT_BACK_CAMERA))
                                        CameraSelector.DEFAULT_BACK_CAMERA
                                    else CameraSelector.DEFAULT_FRONT_CAMERA
                                states =
                                    p.bindToLifecycle(activity, lens, preview, analyzer)
                                        .cameraInfo
                                        .cameraState
                                states?.observe(activity, observer)
                            } catch (_: Exception) {
                                failure = "카메라를 시작할 수 없습니다."
                            }
                    },
                    activity.mainExecutor,
                )
                onDispose {
                    finished.set(true)
                    view.previewStreamState.removeObserver(stream)
                    states?.removeObserver(observer)
                    analyzer.clearAnalyzer()
                    camera?.unbind(preview, analyzer)
                    executor.shutdown()
                }
            }

            Viewfinder()
            if (waiting) CircularProgressIndicator(color = Color.White)
        }
        Row(
            Modifier.align(Alignment.TopCenter).fillMaxWidth().padding(8.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            IconButton(close) { Icon(Icons.Outlined.Close, "닫기", tint = Color.White) }
            Text(
                "QR 코드 스캔",
                Modifier.weight(1f),
                color = Color.White,
                fontSize = 18.sp,
                fontWeight = FontWeight.SemiBold,
                textAlign = TextAlign.Center,
            )
            Spacer(Modifier.width(48.dp))
        }
        if (failure.isEmpty()) {
            Text(
                "직접 연 브라우저의 QR 코드를 비춰 주세요.",
                Modifier.align(Alignment.BottomCenter)
                    .padding(horizontal = 24.dp, vertical = 24.dp),
                fontSize = 15.sp,
                lineHeight = 22.sp,
                textAlign = TextAlign.Center,
                color = Color.White,
            )
        } else {
            Column(
                Modifier.padding(top = 64.dp)
                    .widthIn(max = 380.dp)
                    .verticalScroll(rememberScrollState())
                    .padding(24.dp),
                horizontalAlignment = Alignment.CenterHorizontally,
                verticalArrangement = Arrangement.spacedBy(16.dp),
            ) {
                Icon(Icons.Outlined.NoPhotography, null, Modifier.size(40.dp), tint = Color.White)
                Text(
                    if (allowed) "카메라 연결 오류" else "카메라 권한이 필요해요",
                    fontWeight = FontWeight.SemiBold,
                    fontSize = 21.sp,
                    color = Color.White,
                )
                Text(
                    failure,
                    textAlign = TextAlign.Center,
                    fontSize = 15.sp,
                    lineHeight = 22.sp,
                    color = Color.White.copy(alpha = .8f),
                )
                Button(
                    onClick = {
                        waiting = true
                        if (allowed) failure = ""
                        else {
                            val settings =
                                Intent(
                                    Settings.ACTION_APPLICATION_DETAILS_SETTINGS,
                                    Uri.fromParts("package", activity.packageName, null),
                                )
                            runCatching { activity.startActivity(settings) }
                                .onFailure { permission.launch(Manifest.permission.CAMERA) }
                        }
                    },
                    shape = RoundedCornerShape(12.dp),
                ) {
                    Text(if (allowed) "다시 시도" else "설정 열기")
                }
            }
        }
    }
}

@Composable
private fun Viewfinder() {
    Canvas(Modifier.fillMaxSize()) {
        val edge = minOf(size.width * .72f, size.height * .52f, 336.dp.toPx())
        val left = center.x - edge / 2
        val top = center.y - edge / 2
        val scrim = Color.Black.copy(alpha = .58f)
        drawRect(scrim, size = Size(size.width, top))
        drawRect(scrim, Offset(0f, top + edge), Size(size.width, top))
        drawRect(scrim, Offset(0f, top), Size(left, edge))
        drawRect(scrim, Offset(left + edge, top), Size(left, edge))
        val length = minOf(30.dp.toPx(), edge * .25f)
        val bracket =
            Path().apply {
                moveTo(left, top + length)
                lineTo(left, top)
                lineTo(left + length, top)
            }
        repeat(4) { idx ->
            rotate(idx * 90f) {
                drawPath(
                    bracket,
                    Color.White,
                    style =
                        Stroke(width = 3.dp.toPx(), cap = StrokeCap.Round, join = StrokeJoin.Round),
                )
            }
        }
    }
}
