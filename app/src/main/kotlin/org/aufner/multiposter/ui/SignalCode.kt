package org.aufner.multiposter.ui

import android.content.ActivityNotFoundException
import android.content.ClipData
import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.graphics.Bitmap
import android.graphics.Color
import androidx.core.content.FileProvider
import com.google.zxing.BarcodeFormat
import com.google.zxing.EncodeHintType
import com.google.zxing.qrcode.QRCodeWriter
import com.google.zxing.qrcode.decoder.ErrorCorrectionLevel
import org.aufner.multiposter.MainActivity
import java.io.File
import java.io.IOException
import java.io.OutputStream

class SignalCodeProvider : FileProvider()

private const val SIDE = 768
private const val QUIET_ZONE_MODULES = 4
private const val PNG_QUALITY = 100

internal fun signalMatrix(address: String) =
    QRCodeWriter().encode(
        address,
        BarcodeFormat.QR_CODE,
        SIDE,
        SIDE,
        mapOf(
            EncodeHintType.ERROR_CORRECTION to ErrorCorrectionLevel.M,
            EncodeHintType.MARGIN to QUIET_ZONE_MODULES,
        ),
    )

/** Only pixels leave the encoder. Keep the four-module white quiet zone supplied by ZXing. */
internal class SignalCode(
    address: String,
) {
    private val pixels: IntArray

    init {
        val matrix = signalMatrix(address)
        pixels = IntArray(SIDE * SIDE) { if (matrix[it % SIDE, it / SIDE]) Color.BLACK else Color.WHITE }
    }

    fun bitmap(): Bitmap = Bitmap.createBitmap(pixels, SIDE, SIDE, Bitmap.Config.ARGB_8888)

    fun writePng(output: OutputStream): Boolean = bitmap().compress(Bitmap.CompressFormat.PNG, PNG_QUALITY, output)
}

/** A single shareable file per attempt. Closing also prevents a late encoder from recreating it. */
internal class SignalShare(
    cache: File,
    private val encode: (SignalCode, OutputStream) -> Boolean = SignalCode::writePng,
) {
    private val directory = File(cache, "signal-qr")
    private var file: File? = null
    private var closed = false

    @Synchronized
    fun write(code: SignalCode): File? {
        if (closed) return null
        return file?.takeIf { it.isFile } ?: create(code)
    }

    private fun create(code: SignalCode): File? =
        try {
            directory.mkdirs()
            val png = File.createTempFile(prefix, ".png", directory)
            file = png
            if (!png.outputStream().use { encode(code, it) }) throw IOException()
            png
        } catch (_: IOException) {
            clear()
            null
        }

    @Synchronized
    fun close() {
        closed = true
        clear()
    }

    private fun clear() {
        file?.delete()
        file = null
    }

    companion object {
        private val prefix =
            "code-" +
                java.util.UUID
                    .randomUUID()
                    .toString() + "-"

        /** Android may have killed the previous process without giving the screen a chance to close. */
        fun clearStale(cache: File) {
            File(cache, "signal-qr").listFiles()?.filterNot { it.name.startsWith(prefix) }?.forEach { it.delete() }
        }
    }
}

/** Hands a file to another app: to [app] if it is installed, otherwise to the one the user picks. */
internal fun Context.shareFile(
    file: File,
    mime: String,
    text: String = "",
    app: String? = null,
): Boolean =
    try {
        val uri = FileProvider.getUriForFile(this, "$packageName.signalcode", file)
        val send =
            Intent(Intent.ACTION_SEND).apply {
                type = mime
                if (text.isNotBlank()) putExtra(Intent.EXTRA_TEXT, text)
                putExtra(Intent.EXTRA_STREAM, uri)
                clipData = ClipData.newRawUri(null, uri)
                addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
            }
        val chooser = Intent.createChooser(send, null)
        chooser.putExtra(Intent.EXTRA_EXCLUDE_COMPONENTS, arrayOf(ComponentName(this, MainActivity::class.java)))
        if (app == null || !opens(Intent(send).setPackage(app))) startActivity(chooser)
        true
    } catch (_: ActivityNotFoundException) {
        false
    } catch (_: SecurityException) {
        false
    } catch (_: IllegalArgumentException) {
        false
    }

private fun Context.opens(intent: Intent): Boolean =
    try {
        startActivity(intent)
        true
    } catch (_: ActivityNotFoundException) {
        false
    }
