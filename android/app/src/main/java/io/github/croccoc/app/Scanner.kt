package io.github.croccoc.app

import android.Manifest
import android.annotation.SuppressLint
import android.content.Context
import android.content.pm.PackageManager
import android.graphics.ImageFormat
import android.graphics.Matrix
import android.graphics.RectF
import android.graphics.SurfaceTexture
import android.hardware.camera2.CameraCaptureSession
import android.hardware.camera2.CameraCharacteristics
import android.hardware.camera2.CameraDevice
import android.hardware.camera2.CameraManager
import android.hardware.camera2.CaptureRequest
import android.hardware.camera2.params.OutputConfiguration
import android.hardware.camera2.params.SessionConfiguration
import android.media.ImageReader
import android.os.Handler
import android.os.HandlerThread
import android.os.Looper
import android.os.SystemClock
import android.util.Size
import android.view.Surface
import android.view.TextureView
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.viewinterop.AndroidView
import androidx.lifecycle.compose.LifecycleStartEffect
import java.util.concurrent.Executor

/** What a scanned or pasted text is for. */
sealed interface Scanned {
    data class Code(val code: String) : Scanned

    data class Pairing(val payload: String) : Scanned

    companion object {
        private val CODE = Regex("(?<![0-9a-fA-F])[0-9a-fA-F]{32}(?![0-9a-fA-F])")

        /** A pairing payload holds hex values too, so it is recognised first. */
        fun parse(raw: String): Scanned? {
            val text = raw.trim()
            if (text.startsWith("{")) return if (text.contains("\"publicKey")) Pairing(text) else null
            return CODE.find(text)?.let { Code(it.value) }
        }
    }
}

/** Shows the back camera and gives the text of QR codes in its picture. Frames never leave the phone. */
private class QrCamera(context: Context, private val view: TextureView, private val onFail: () -> Unit, private val onText: (String) -> Unit) :
    TextureView.SurfaceTextureListener {
    private val manager = context.getSystemService(CameraManager::class.java)
    private val main = Handler(Looper.getMainLooper())
    private val thread = HandlerThread("croccoc-scan").apply { start() }
    private val handler = Handler(thread.looper)
    private val executor = Executor { handler.post(it) }
    private var device: CameraDevice? = null
    private var reader: ImageReader? = null
    private var preview: Size? = null
    private var sensorTurn = 90
    private var lastText = ""
    private var lastAt = 0L
    private var nextRead = 0L

    @Volatile
    private var closed = false

    fun start() {
        view.surfaceTextureListener = this
        view.surfaceTexture?.let { open(it) }
    }

    override fun onSurfaceTextureAvailable(texture: SurfaceTexture, width: Int, height: Int) = open(texture)

    override fun onSurfaceTextureSizeChanged(texture: SurfaceTexture, width: Int, height: Int) = turn()

    override fun onSurfaceTextureDestroyed(texture: SurfaceTexture): Boolean {
        close()
        return true
    }

    override fun onSurfaceTextureUpdated(texture: SurfaceTexture) = Unit

    private fun fail() {
        main.post { if (!closed) onFail() }
    }

    /** The largest size up to 1080p. A pairing code has many small modules. */
    private fun pick(sizes: Array<Size>?): Size? = sizes.orEmpty().filter { it.width <= 1920 && it.height <= 1088 }.maxByOrNull { it.width * it.height }

    @SuppressLint("MissingPermission")
    private fun open(texture: SurfaceTexture) {
        try {
            val id = manager.cameraIdList.firstOrNull {
                manager.getCameraCharacteristics(it)[CameraCharacteristics.LENS_FACING] == CameraCharacteristics.LENS_FACING_BACK
            } ?: manager.cameraIdList.firstOrNull() ?: return fail()
            val traits = manager.getCameraCharacteristics(id)
            sensorTurn = traits[CameraCharacteristics.SENSOR_ORIENTATION] ?: 90
            val map = traits[CameraCharacteristics.SCALER_STREAM_CONFIGURATION_MAP] ?: return fail()
            val frame = pick(map.getOutputSizes(ImageFormat.YUV_420_888)) ?: return fail()
            val shown = map.getOutputSizes(SurfaceTexture::class.java).orEmpty()
                .filter { it.width * frame.height == it.height * frame.width }.toTypedArray().let(::pick) ?: frame
            preview = shown
            texture.setDefaultBufferSize(shown.width, shown.height)
            turn()
            val frames = ImageReader.newInstance(frame.width, frame.height, ImageFormat.YUV_420_888, 2)
            frames.setOnImageAvailableListener({ read(it) }, handler)
            reader = frames
            val continuous = traits[CameraCharacteristics.CONTROL_AF_AVAILABLE_MODES]
                ?.contains(CaptureRequest.CONTROL_AF_MODE_CONTINUOUS_PICTURE) == true
            manager.openCamera(id, executor, object : CameraDevice.StateCallback() {
                override fun onOpened(camera: CameraDevice) {
                    if (closed) return camera.close()
                    device = camera
                    stream(camera, listOf(Surface(texture), frames.surface), continuous)
                }

                override fun onDisconnected(camera: CameraDevice) {
                    camera.close()
                    fail()
                }

                override fun onError(camera: CameraDevice, error: Int) {
                    camera.close()
                    fail()
                }
            })
        } catch (error: Exception) {
            // Another app or a device policy can block the camera at any moment.
            fail()
        }
    }

    private fun stream(camera: CameraDevice, targets: List<Surface>, continuous: Boolean) {
        try {
            val request = camera.createCaptureRequest(CameraDevice.TEMPLATE_PREVIEW).apply {
                targets.forEach(::addTarget)
                if (continuous) set(CaptureRequest.CONTROL_AF_MODE, CaptureRequest.CONTROL_AF_MODE_CONTINUOUS_PICTURE)
            }.build()
            val callback = object : CameraCaptureSession.StateCallback() {
                override fun onConfigured(session: CameraCaptureSession) {
                    if (!closed) runCatching { session.setRepeatingRequest(request, null, handler) }.onFailure { fail() }
                }

                override fun onConfigureFailed(session: CameraCaptureSession) = fail()
            }
            camera.createCaptureSession(
                SessionConfiguration(SessionConfiguration.SESSION_REGULAR, targets.map(::OutputConfiguration), executor, callback),
            )
        } catch (error: Exception) {
            fail()
        }
    }

    private fun read(source: ImageReader) {
        val image = runCatching { source.acquireLatestImage() }.getOrNull() ?: return
        val text = image.use {
            // A pause between frames keeps the phone cool.
            if (closed || SystemClock.uptimeMillis() < nextRead) return
            val plane = it.planes[0]
            val luma = ByteArray(plane.buffer.remaining())
            plane.buffer.get(luma)
            // The last row can be shorter than the stride.
            val rows = (luma.size + plane.rowStride - it.width) / plane.rowStride
            QrDecoder.decode(luma, it.width, minOf(it.height, rows), plane.rowStride).also { nextRead = SystemClock.uptimeMillis() + 100 }
        } ?: return
        val now = System.currentTimeMillis()
        if (text == lastText && now - lastAt < 3_000) return
        lastText = text
        lastAt = now
        main.post { if (!closed) onText(text) }
    }

    /** Fills the view with the picture without stretching it. */
    private fun turn() {
        val size = preview ?: return
        val width = view.width.toFloat()
        val height = view.height.toFloat()
        if (width == 0f || height == 0f) return
        val turns = view.display?.rotation ?: 0
        // The system already turns the picture for the natural position of the phone.
        val upright = sensorTurn % 180 == 90
        val pictureWidth = (if (upright) size.height else size.width).toFloat()
        val pictureHeight = (if (upright) size.width else size.height).toFloat()
        val picture = RectF(0f, 0f, pictureWidth, pictureHeight).apply { offset(width / 2 - centerX(), height / 2 - centerY()) }
        val matrix = Matrix()
        matrix.setRectToRect(RectF(0f, 0f, width, height), picture, Matrix.ScaleToFit.FILL)
        matrix.postRotate(-90f * turns, width / 2, height / 2)
        val sideways = turns % 2 == 1
        val scale = maxOf(
            width / (if (sideways) pictureHeight else pictureWidth),
            height / (if (sideways) pictureWidth else pictureHeight),
        )
        matrix.postScale(scale, scale, width / 2, height / 2)
        view.setTransform(matrix)
    }

    fun close() {
        if (closed) return
        closed = true
        handler.post {
            runCatching { device?.close() }
            runCatching { reader?.close() }
            thread.quitSafely()
        }
    }
}

/** A camera window that reads QR codes, with the permission request inside. */
@Composable
fun ScannerCard(hint: String, message: String = "", onText: (String) -> Unit) {
    val context = LocalContext.current
    val palette = LocalCrocPalette.current
    val latest by rememberUpdatedState(onText)
    var allowed by remember { mutableStateOf(context.checkSelfPermission(Manifest.permission.CAMERA) == PackageManager.PERMISSION_GRANTED) }
    var refused by remember { mutableStateOf(false) }
    var failed by remember { mutableStateOf(false) }
    var onScreen by remember { mutableStateOf(false) }
    // The system takes the camera away when the app is not on screen.
    LifecycleStartEffect(Unit) {
        onScreen = true
        failed = false
        onStopOrDispose { onScreen = false }
    }
    val request = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) {
        allowed = it
        refused = !it
    }
    Surface(
        color = Color(0xFF0A0D10),
        shape = RoundedCornerShape(18.dp),
        border = BorderStroke(1.dp, palette.border),
        modifier = Modifier.fillMaxWidth().height(if (allowed && !failed) 340.dp else 210.dp),
    ) {
        Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
            if (allowed && !failed && onScreen) {
                AndroidView(
                    factory = { ctx ->
                        TextureView(ctx).also { view ->
                            view.tag = QrCamera(ctx, view, { failed = true }) { latest(it) }.also { it.start() }
                        }
                    },
                    onRelease = { (it.tag as QrCamera).close() },
                    modifier = Modifier.fillMaxSize().clip(RoundedCornerShape(18.dp)),
                )
            }
            Canvas(Modifier.fillMaxSize().padding(20.dp)) {
                val corner = 26.dp.toPx()
                val stroke = 2.5.dp.toPx()
                val amber = Color(0xFFFFC247)
                for (x in listOf(0f, size.width)) for (y in listOf(0f, size.height)) {
                    val inwardX = if (x == 0f) corner else -corner
                    val inwardY = if (y == 0f) corner else -corner
                    drawLine(amber, Offset(x, y), Offset(x + inwardX, y), stroke, StrokeCap.Round)
                    drawLine(amber, Offset(x, y), Offset(x, y + inwardY), stroke, StrokeCap.Round)
                }
            }
            if (allowed && !failed) {
                Surface(
                    color = Color(0xCC0A0D10),
                    shape = RoundedCornerShape(10.dp),
                    modifier = Modifier.align(Alignment.BottomCenter).padding(28.dp),
                ) {
                    Text(
                        text = message.ifEmpty { hint },
                        fontSize = 12.5.sp,
                        color = if (message.isEmpty()) Color(0xFFF2F4F0) else Color(0xFFFFC247),
                        textAlign = TextAlign.Center,
                        modifier = Modifier.padding(horizontal = 12.dp, vertical = 8.dp),
                    )
                }
            } else {
                Column(
                    modifier = Modifier.padding(horizontal = 36.dp),
                    horizontalAlignment = Alignment.CenterHorizontally,
                    verticalArrangement = Arrangement.spacedBy(12.dp),
                ) {
                    Text(
                        text = stringResource(
                            when {
                                failed -> R.string.camera_failed
                                refused -> R.string.camera_refused
                                else -> R.string.camera_why
                            },
                        ),
                        fontSize = 12.5.sp,
                        lineHeight = 18.sp,
                        color = Color(0xFFB4C0BE),
                        textAlign = TextAlign.Center,
                    )
                    if (failed) {
                        PrimaryButton(stringResource(R.string.camera_retry)) { failed = false }
                    } else if (!refused) {
                        PrimaryButton(stringResource(R.string.camera_on)) { request.launch(Manifest.permission.CAMERA) }
                    }
                }
            }
        }
    }
}
