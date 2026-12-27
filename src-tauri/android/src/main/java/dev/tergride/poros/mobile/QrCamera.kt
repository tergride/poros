package dev.tergride.poros.mobile

import android.Manifest
import android.app.Activity
import android.app.AlertDialog
import android.content.pm.PackageManager
import android.graphics.Bitmap
import android.graphics.Matrix
import android.graphics.SurfaceTexture
import android.hardware.camera2.CameraCaptureSession
import android.hardware.camera2.CameraCharacteristics
import android.hardware.camera2.CameraDevice
import android.hardware.camera2.CameraManager
import android.hardware.camera2.params.OutputConfiguration
import android.hardware.camera2.params.SessionConfiguration
import android.os.SystemClock
import android.util.Base64
import android.view.Surface
import android.view.TextureView
import android.view.WindowManager
import org.json.JSONObject
import java.io.ByteArrayOutputStream

internal class QrCamera(
    private val owner: Activity,
    private val client: CoreRuntime.Client,
    private val answer: (String) -> Unit,
) : TextureView.SurfaceTextureListener {
    private val preview = object : TextureView(owner) {
        override fun onMeasure(widthMeasureSpec: Int, heightMeasureSpec: Int) {
            val width = MeasureSpec.getSize(widthMeasureSpec)
            val height = MeasureSpec.getSize(heightMeasureSpec)
            val side = if (height == 0) width else minOf(width, height)
            setMeasuredDimension(side, side)
        }
    }
    private var dialog: AlertDialog? = null
    private var camera: CameraDevice? = null
    private var output: Surface? = null
    private var closed = false
    private var busy = false
    private var nextScan = 0L
    private var aspect = 1f
    private val timeout = Runnable { fail("camera_timeout") }

    fun show(title: String) {
        preview.surfaceTextureListener = this
        try {
            val window = AlertDialog.Builder(owner, android.R.style.Theme_Material_Dialog_Alert).setTitle(title).setView(preview)
                .setNegativeButton(android.R.string.cancel) { _, _ -> cancel() }
                .setOnCancelListener { cancel() }.create()
            dialog = window
            window.window?.addFlags(WindowManager.LayoutParams.FLAG_SECURE)
            window.show()
            preview.postDelayed(timeout, 60_000)
        } catch (_: RuntimeException) {
            fail()
        }
    }

    fun cancel() = fail("canceled")

    private fun fail(reason: String = "camera_failed") = finish(JSONObject().put("error", reason).toString())

    private fun finish(result: String) {
        if (closed) return
        closed = true
        if (busy) {
            client.run({ String(NativeCore.call("""{"action":"discard"}""".toByteArray())) }) {}
        }
        preview.removeCallbacks(timeout)
        preview.surfaceTextureListener = null
        camera?.close()
        output?.release()
        dialog?.dismiss()
        answer(result)
    }

    override fun onSurfaceTextureAvailable(texture: SurfaceTexture, width: Int, height: Int) {
        if (closed) return
        if (owner.checkSelfPermission(Manifest.permission.CAMERA) != PackageManager.PERMISSION_GRANTED) {
            return fail("camera_permission")
        }
        try {
            val manager = owner.getSystemService(CameraManager::class.java)
            val id = manager.cameraIdList.firstOrNull {
                manager.getCameraCharacteristics(it)[CameraCharacteristics.LENS_FACING] == CameraCharacteristics.LENS_FACING_BACK
            } ?: return fail()
            val info = manager.getCameraCharacteristics(id)
            val sizes = info[CameraCharacteristics.SCALER_STREAM_CONFIGURATION_MAP]
                ?.getOutputSizes(SurfaceTexture::class.java) ?: return fail()
            val size = sizes.filter { maxOf(it.width, it.height) <= 1280 }.maxByOrNull { it.width * it.height }
                ?: sizes.minByOrNull { it.width * it.height } ?: return fail()
            texture.setDefaultBufferSize(size.width, size.height)
            val rotated = info[CameraCharacteristics.SENSOR_ORIENTATION] in listOf(90, 270)
            aspect = if (rotated) size.height.toFloat() / size.width else size.width.toFloat() / size.height
            onSurfaceTextureSizeChanged(texture, width, height)
            val surface = Surface(texture)
            output = surface
            manager.openCamera(id, owner.mainExecutor, object : CameraDevice.StateCallback() {
                override fun onOpened(device: CameraDevice) {
                    if (closed) return device.close()
                    camera = device
                    startPreview(device, surface)
                }

                override fun onDisconnected(device: CameraDevice) {
                    device.close()
                    fail()
                }

                override fun onError(device: CameraDevice, error: Int) = onDisconnected(device)
            })
        } catch (_: Exception) {
            fail()
        }
    }

    private fun startPreview(device: CameraDevice, surface: Surface) {
        val listener = object : CameraCaptureSession.StateCallback() {
            override fun onConfigured(session: CameraCaptureSession) {
                if (closed) return session.close()
                try {
                    val request = device.createCaptureRequest(CameraDevice.TEMPLATE_PREVIEW)
                    request.addTarget(surface)
                    session.setRepeatingRequest(request.build(), null, null)
                } catch (_: Exception) {
                    fail()
                }
            }

            override fun onConfigureFailed(session: CameraCaptureSession) = fail()
        }
        try {
            device.createCaptureSession(SessionConfiguration(SessionConfiguration.SESSION_REGULAR,
                listOf(OutputConfiguration(surface)), owner.mainExecutor, listener))
        } catch (_: Exception) {
            fail()
        }
    }

    override fun onSurfaceTextureSizeChanged(texture: SurfaceTexture, width: Int, height: Int) {
        val scale = aspect * height / width
        preview.setTransform(Matrix().apply {
            setScale(maxOf(1f, scale), maxOf(1f, 1f / scale), width / 2f, height / 2f)
        })
    }

    override fun onSurfaceTextureDestroyed(texture: SurfaceTexture): Boolean {
        cancel()
        return true
    }

    override fun onSurfaceTextureUpdated(texture: SurfaceTexture) {
        val now = SystemClock.elapsedRealtime()
        if (closed || busy || now < nextScan) return
        nextScan = now + 650
        val frame = try { preview.getBitmap(960, 960) } catch (_: RuntimeException) { null } ?: return
        busy = true
        client.run({
            try {
                val output = ByteArrayOutputStream()
                check(frame.compress(Bitmap.CompressFormat.JPEG, 92, output))
                val request = JSONObject().put("action", "preview").put("kind", "qr")
                    .put("text", Base64.encodeToString(output.toByteArray(), Base64.NO_WRAP))
                MobileFiles.execute(owner.contentResolver, request, null)
            } finally {
                frame.recycle()
            }
        }) { result ->
            owner.runOnUiThread {
                busy = false
                if (closed) return@runOnUiThread
                val error = try { JSONObject(result).optString("error") } catch (_: Exception) { return@runOnUiThread fail() }
                if (error != "bad_picture") finish(result)
            }
        }
    }
}
