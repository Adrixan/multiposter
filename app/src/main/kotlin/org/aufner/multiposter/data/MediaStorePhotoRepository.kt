package org.aufner.multiposter.data

import android.app.PendingIntent
import android.content.ContentResolver
import android.content.ContentUris
import android.content.ContentValues
import android.content.Context
import android.database.ContentObserver
import android.graphics.Bitmap
import android.graphics.ImageDecoder
import android.net.Uri
import android.os.Bundle
import android.provider.MediaStore
import android.provider.OpenableColumns
import android.system.Os
import android.system.OsConstants
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineDispatcher
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.channels.awaitClose
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.callbackFlow
import kotlinx.coroutines.flow.conflate
import kotlinx.coroutines.withContext
import org.aufner.multiposter.domain.Photo
import org.aufner.multiposter.domain.PhotoFolder
import org.aufner.multiposter.domain.PhotoRepository
import java.io.File
import java.io.FileOutputStream
import java.io.IOException
import java.util.UUID

private const val MIN_JPEG_EDGE_PX = 320
private const val MAX_JPEG_EDGE_PX = 8192
private const val MIN_JPEG_QUALITY = 50
private const val MAX_JPEG_QUALITY = 100
private const val MILLIS_PER_SECOND = 1000L

class MediaStorePhotoRepository(
    context: Context,
    private val io: CoroutineDispatcher = Dispatchers.IO,
) : PhotoRepository {
    private val resolver = context.contentResolver
    private val cacheDir = context.cacheDir

    override val changes: Flow<Unit> =
        callbackFlow {
            val observer =
                object : ContentObserver(null) {
                    override fun onChange(selfChange: Boolean) {
                        trySend(Unit)
                    }
                }
            val registered =
                try {
                    resolver.registerContentObserver(imagesUri, true, observer)
                    true
                } catch (_: SecurityException) {
                    false
                }
            awaitClose {
                if (registered) {
                    resolver.unregisterContentObserver(observer)
                }
            }
        }.conflate()

    override suspend fun recentPhotos(
        limit: Int,
        folderId: Long?,
        sinceMillis: Long?,
    ): List<Photo> =
        withContext(io) {
            if (limit <= 0) return@withContext emptyList()

            val collection = imagesUri
            try {
                resolver
                    .query(collection, photoProjection, imageQueryArgs(folderId = folderId), null)
                    ?.use { cursor ->
                        selectRecentImageRows(
                            rows = imageRowsFromCursor(cursor),
                            limit = limit,
                            sinceMillis = sinceMillis,
                        ).map { row ->
                            Photo(
                                mediaId = row.mediaId,
                                mediaUri = ContentUris.withAppendedId(collection, row.mediaId),
                                displayName = row.displayName,
                                dateTakenMillis = row.dateMillis,
                                dateModifiedSeconds = row.dateModifiedSeconds,
                            )
                        }
                    }.orEmpty()
            } catch (_: SecurityException) {
                emptyList()
            }
        }

    override suspend fun folders(): List<PhotoFolder> =
        withContext(io) {
            val collection = imagesUri
            val projection =
                arrayOf(
                    MediaStore.Images.Media._ID,
                    MediaStore.Images.Media.BUCKET_ID,
                    MediaStore.Images.Media.BUCKET_DISPLAY_NAME,
                    MediaStore.Images.Media.RELATIVE_PATH,
                    MediaStore.Images.Media.DATE_TAKEN,
                    MediaStore.Images.Media.DATE_ADDED,
                )
            try {
                resolver
                    .query(collection, projection, imageQueryArgs(), null)
                    ?.use { cursor -> foldersFromCursor(cursor, collection) }
                    .orEmpty()
            } catch (_: SecurityException) {
                emptyList()
            }
        }

    override suspend fun resolveShared(uri: Uri): Photo? =
        withContext(io) {
            try {
                if (uri.authority == "media") {
                    queryMediaPhoto(uri)
                } else {
                    querySharedPhoto(uri)
                }
            } catch (_: SecurityException) {
                null
            }
        }

    private fun queryMediaPhoto(uri: Uri): Photo? =
        resolver.query(uri, photoProjection, null, null, null)?.use { cursor ->
            if (cursor.moveToFirst()) photoFromCursor(cursor, uri) else null
        }

    private fun querySharedPhoto(uri: Uri): Photo? {
        val metadata =
            resolver
                .query(
                    uri,
                    arrayOf(OpenableColumns.DISPLAY_NAME, OpenableColumns.SIZE),
                    null,
                    null,
                    null,
                )?.use { cursor ->
                    if (cursor.moveToFirst()) sharedMetadata(cursor) else null
                } ?: return null
        val (name, size) = metadata

        return resolver
            .query(
                imagesUri,
                photoProjection,
                "${MediaStore.Images.Media.DISPLAY_NAME} = ? AND ${MediaStore.Images.Media.SIZE} = ?",
                arrayOf(name, size.toString()),
                null,
            )?.use { cursor ->
                uniquePhoto(cursor, imagesUri)
            }
    }

    private fun sharedMetadata(cursor: android.database.Cursor): Pair<String, Long>? {
        val nameColumn = cursor.getColumnIndex(OpenableColumns.DISPLAY_NAME)
        val sizeColumn = cursor.getColumnIndex(OpenableColumns.SIZE)
        val hasColumns = nameColumn >= 0 && sizeColumn >= 0
        val hasValues = hasColumns && !cursor.isNull(nameColumn) && !cursor.isNull(sizeColumn)
        return if (hasValues) cursor.getString(nameColumn) to cursor.getLong(sizeColumn) else null
    }

    private fun uniquePhoto(
        cursor: android.database.Cursor,
        uri: Uri,
    ): Photo? {
        val photo = if (cursor.moveToFirst()) photoFromCursor(cursor, uri) else null
        return if (cursor.moveToNext()) null else photo
    }

    override suspend fun prepareJpeg(
        source: Uri,
        maxEdgePx: Int,
        quality: Int,
    ): File {
        require(maxEdgePx in MIN_JPEG_EDGE_PX..MAX_JPEG_EDGE_PX) {
            "maxEdgePx must be between $MIN_JPEG_EDGE_PX and $MAX_JPEG_EDGE_PX"
        }
        require(quality in MIN_JPEG_QUALITY..MAX_JPEG_QUALITY) {
            "quality must be between $MIN_JPEG_QUALITY and $MAX_JPEG_QUALITY"
        }

        return withContext(io) {
            var output: File? = null
            var bitmap: Bitmap? = null
            try {
                val outgoingDir = File(cacheDir, "outgoing")
                if (!outgoingDir.exists() && !outgoingDir.mkdirs()) {
                    throw IOException("Unable to create photo cache")
                }
                Os.chmod(
                    outgoingDir.absolutePath,
                    OsConstants.S_IRWXU,
                )
                cleanStaleFiles(outgoingDir)

                val outputFile = File(outgoingDir, "${UUID.randomUUID()}.jpg")
                output = outputFile
                val decoded =
                    ImageDecoder.decodeBitmap(
                        ImageDecoder.createSource(resolver, source),
                    ) { decoder, info, _ ->
                        val target = targetSize(info.size.width, info.size.height, maxEdgePx)
                        decoder.setTargetSize(target.first, target.second)
                        decoder.allocator = ImageDecoder.ALLOCATOR_SOFTWARE
                    }
                bitmap = decoded
                FileOutputStream(outputFile).use { stream ->
                    if (!decoded.compress(Bitmap.CompressFormat.JPEG, quality, stream)) {
                        throw IOException("Unable to encode photo")
                    }
                }
                outputFile
            } catch (cancelled: CancellationException) {
                output?.delete()
                throw cancelled
            } catch (_: Exception) {
                output?.delete()
                throw IOException("Unable to prepare photo")
            } finally {
                bitmap?.recycle()
            }
        }
    }

    override fun deleteRequest(photo: Photo): PendingIntent =
        MediaStore.createDeleteRequest(resolver, listOf(photo.mediaUri))

    override fun writeRequest(photo: Photo): PendingIntent =
        MediaStore.createWriteRequest(resolver, listOf(photo.mediaUri))

    override suspend fun move(
        photo: Photo,
        relativePath: String,
    ): Boolean {
        val normalisedPath = normaliseRelativePath(relativePath) ?: return false
        return withContext(io) {
            try {
                resolver.update(
                    photo.mediaUri,
                    ContentValues().apply {
                        put(MediaStore.Images.Media.RELATIVE_PATH, normalisedPath)
                    },
                    null,
                    null,
                ) == 1
            } catch (_: SecurityException) {
                false
            } catch (_: IllegalArgumentException) {
                false
            }
        }
    }

    private fun cleanStaleFiles(directory: File) {
        val now = System.currentTimeMillis()
        val files = directory.listFiles() ?: throw IOException("Unable to inspect photo cache")
        files.filter { it.isFile && isStale(it.lastModified(), now) }.forEach { file ->
            if (!file.delete() && file.exists()) throw IOException("Unable to clean photo cache")
        }
    }

    private fun photoFromCursor(
        cursor: android.database.Cursor,
        uri: Uri,
    ): Photo? {
        val nameIndex = cursor.getColumnIndex(MediaStore.Images.Media.DISPLAY_NAME)
        if (nameIndex < 0 || cursor.isNull(nameIndex)) return null

        val id = cursor.getLong(cursor.getColumnIndexOrThrow(MediaStore.Images.Media._ID))
        val takenIndex = cursor.getColumnIndex(MediaStore.Images.Media.DATE_TAKEN)
        val addedIndex = cursor.getColumnIndex(MediaStore.Images.Media.DATE_ADDED)
        val modifiedIndex = cursor.getColumnIndex(MediaStore.Images.Media.DATE_MODIFIED)
        val dateTakenMillis = rowDateMillis(cursor, takenIndex, addedIndex)
        val dateModifiedSeconds = longOrNull(cursor, modifiedIndex)?.coerceAtLeast(0L) ?: 0L
        val mediaUri = if (uri == imagesUri) ContentUris.withAppendedId(uri, id) else uri
        return Photo(id, mediaUri, cursor.getString(nameIndex), dateTakenMillis, dateModifiedSeconds)
    }

    private val imagesUri: Uri
        get() = MediaStore.Images.Media.getContentUri(MediaStore.VOLUME_EXTERNAL)

    private val photoProjection: Array<String>
        get() =
            arrayOf(
                MediaStore.Images.Media._ID,
                MediaStore.Images.Media.DISPLAY_NAME,
                MediaStore.Images.Media.DATE_TAKEN,
                MediaStore.Images.Media.DATE_ADDED,
                MediaStore.Images.Media.DATE_MODIFIED,
            )
}

internal data class ImageRow(
    val mediaId: Long,
    val displayName: String,
    val dateTakenMillis: Long?,
    val dateAddedSeconds: Long?,
    val dateModifiedSeconds: Long = 0L,
)

internal data class SortedPhotoRow(
    val mediaId: Long,
    val displayName: String,
    val dateMillis: Long,
    val dateModifiedSeconds: Long,
)

internal fun selectRecentImageRows(
    rows: Sequence<ImageRow>,
    limit: Int,
    sinceMillis: Long? = null,
): List<SortedPhotoRow> {
    if (limit <= 0) return emptyList()
    return rows
        .mapNotNull { row ->
            val dateMillis = resolveRowDateMillis(row.dateTakenMillis, row.dateAddedSeconds)
            if (sinceMillis != null && dateMillis < sinceMillis) {
                null
            } else {
                SortedPhotoRow(
                    mediaId = row.mediaId,
                    displayName = row.displayName,
                    dateMillis = dateMillis,
                    dateModifiedSeconds = row.dateModifiedSeconds.coerceAtLeast(0L),
                )
            }
        }.sortedWith(
            compareByDescending<SortedPhotoRow> { it.dateMillis }
                .thenByDescending { it.mediaId },
        ).take(limit)
        .toList()
}

internal data class BucketRow(
    val bucketId: Long,
    val bucketName: String?,
    val photoUri: Uri,
    val relativePath: String? = null,
    val dateMillis: Long = 0L,
)

private class FolderAccumulator(
    val id: Long,
    var name: String,
    var photoCount: Int,
    var coverUri: Uri,
    var relativePath: String,
    var newestDateMillis: Long,
) {
    fun add(
        row: BucketRow,
        name: String,
        path: String,
    ) {
        photoCount += 1
        if (this.name.isBlank() && name.isNotBlank()) {
            this.name = name
        }
        if (row.dateMillis > newestDateMillis) {
            newestDateMillis = row.dateMillis
            coverUri = row.photoUri
            if (path.isNotBlank()) relativePath = path
        } else if (relativePath.isBlank() && path.isNotBlank()) {
            relativePath = path
        }
    }
}

internal fun resolveRowDateMillis(
    dateTakenMillis: Long?,
    dateAddedSeconds: Long?,
): Long {
    val taken = dateTakenMillis?.takeIf { it > 0L }
    if (taken != null) return taken
    val added = dateAddedSeconds?.takeIf { it > 0L }
    return if (added != null) added * MILLIS_PER_SECOND else 0L
}

private fun longOrNull(
    cursor: android.database.Cursor,
    columnIndex: Int,
): Long? =
    if (columnIndex >= 0 && !cursor.isNull(columnIndex)) {
        cursor.getLong(columnIndex)
    } else {
        null
    }

private fun rowDateMillis(
    cursor: android.database.Cursor,
    takenIndex: Int,
    addedIndex: Int,
): Long = resolveRowDateMillis(longOrNull(cursor, takenIndex), longOrNull(cursor, addedIndex))

private fun imageRowsFromCursor(cursor: android.database.Cursor): Sequence<ImageRow> {
    val idIndex = cursor.getColumnIndex(MediaStore.Images.Media._ID)
    val nameIndex = cursor.getColumnIndex(MediaStore.Images.Media.DISPLAY_NAME)
    if (idIndex < 0 || nameIndex < 0) return emptySequence()
    val takenIndex = cursor.getColumnIndex(MediaStore.Images.Media.DATE_TAKEN)
    val addedIndex = cursor.getColumnIndex(MediaStore.Images.Media.DATE_ADDED)
    val modifiedIndex = cursor.getColumnIndex(MediaStore.Images.Media.DATE_MODIFIED)
    return sequence {
        while (cursor.moveToNext()) {
            if (!cursor.isNull(idIndex) && !cursor.isNull(nameIndex)) {
                yield(
                    ImageRow(
                        mediaId = cursor.getLong(idIndex),
                        displayName = cursor.getString(nameIndex),
                        dateTakenMillis = longOrNull(cursor, takenIndex),
                        dateAddedSeconds = longOrNull(cursor, addedIndex),
                        dateModifiedSeconds = longOrNull(cursor, modifiedIndex) ?: 0L,
                    ),
                )
            }
        }
    }
}

internal fun aggregateFolders(rows: Sequence<BucketRow>): List<PhotoFolder> {
    val folders = LinkedHashMap<Long, FolderAccumulator>()
    for (row in rows) {
        val name = row.bucketName?.trim().orEmpty()
        val path =
            row.relativePath
                ?.trim()
                ?.trimEnd('/')
                .orEmpty()
        val existing = folders[row.bucketId]
        if (existing == null) {
            folders[row.bucketId] =
                FolderAccumulator(
                    id = row.bucketId,
                    name = name,
                    photoCount = 1,
                    coverUri = row.photoUri,
                    relativePath = path,
                    newestDateMillis = row.dateMillis,
                )
        } else {
            existing.add(row, name, path)
        }
    }
    return folders.values
        .map {
            PhotoFolder(
                id = it.id,
                name = it.name,
                photoCount = it.photoCount,
                coverUri = it.coverUri,
                relativePath = it.relativePath,
                newestDateMillis = it.newestDateMillis,
            )
        }.sortedByDescending { it.newestDateMillis }
}

private fun foldersFromCursor(
    cursor: android.database.Cursor,
    collection: Uri,
): List<PhotoFolder> {
    val idIndex = cursor.getColumnIndex(MediaStore.Images.Media._ID)
    val bucketIdIndex = cursor.getColumnIndex(MediaStore.Images.Media.BUCKET_ID)
    val bucketNameIndex = cursor.getColumnIndex(MediaStore.Images.Media.BUCKET_DISPLAY_NAME)
    val relativePathIndex = cursor.getColumnIndex(MediaStore.Images.Media.RELATIVE_PATH)
    val takenIndex = cursor.getColumnIndex(MediaStore.Images.Media.DATE_TAKEN)
    val addedIndex = cursor.getColumnIndex(MediaStore.Images.Media.DATE_ADDED)
    if (idIndex < 0 || bucketIdIndex < 0) return emptyList()
    val rows =
        sequence {
            while (cursor.moveToNext()) {
                if (!cursor.isNull(idIndex) && !cursor.isNull(bucketIdIndex)) {
                    val bucketName =
                        if (bucketNameIndex >= 0 && !cursor.isNull(bucketNameIndex)) {
                            cursor.getString(bucketNameIndex)
                        } else {
                            null
                        }
                    val relativePath =
                        if (relativePathIndex >= 0 && !cursor.isNull(relativePathIndex)) {
                            cursor.getString(relativePathIndex)
                        } else {
                            null
                        }
                    val photoUri = ContentUris.withAppendedId(collection, cursor.getLong(idIndex))
                    val dateMillis = rowDateMillis(cursor, takenIndex, addedIndex)
                    yield(
                        BucketRow(
                            bucketId = cursor.getLong(bucketIdIndex),
                            bucketName = bucketName,
                            photoUri = photoUri,
                            relativePath = relativePath,
                            dateMillis = dateMillis,
                        ),
                    )
                }
            }
        }
    return aggregateFolders(rows)
}

private fun imageQueryArgs(folderId: Long? = null): Bundle =
    Bundle().apply {
        if (folderId == null) {
            putString(ContentResolver.QUERY_ARG_SQL_SELECTION, "${MediaStore.Images.Media.IS_PENDING} = 0")
        } else {
            putString(
                ContentResolver.QUERY_ARG_SQL_SELECTION,
                "${MediaStore.Images.Media.IS_PENDING} = 0 AND ${MediaStore.Images.Media.BUCKET_ID} = ?",
            )
            putStringArray(ContentResolver.QUERY_ARG_SQL_SELECTION_ARGS, arrayOf(folderId.toString()))
        }
    }
