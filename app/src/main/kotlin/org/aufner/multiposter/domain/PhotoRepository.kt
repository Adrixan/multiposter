package org.aufner.multiposter.domain

import android.app.PendingIntent
import android.net.Uri
import kotlinx.coroutines.flow.Flow
import java.io.File

/** Gallery access through MediaStore. Implemented by MediaStorePhotoRepository and by fakes. */
interface PhotoRepository {
    /** Emits whenever the device's image collection changes. */
    val changes: Flow<Unit>

    /**
     * Newest images first (DATE_TAKEN, else DATE_ADDED, then media ID descending), optionally filtered to [folderId]
     * (MediaStore `BUCKET_ID`; null = all photos) and rows at or after [sinceMillis], at most [limit]. Empty without
     * read permission.
     */
    suspend fun recentPhotos(
        limit: Int,
        folderId: Long? = null,
        sinceMillis: Long? = null,
    ): List<Photo>

    /** Gallery folders (MediaStore buckets), sorted by their newest photo first. Empty without read permission. */
    suspend fun folders(): List<PhotoFolder>

    /**
     * Maps a URI received through ACTION_SEND to its MediaStore photo: directly for `content://media/...`,
     * otherwise by display name and size. Null when no unique match exists (delete and move are then off).
     */
    suspend fun resolveShared(uri: Uri): Photo?

    /**
     * Decodes [source], downscales to at most [maxEdgePx] on the long side, re-encodes as JPEG with [quality]
     * into the app cache and returns the file. The output carries no EXIF data. The caller deletes it.
     */
    suspend fun prepareJpeg(
        source: Uri,
        maxEdgePx: Int = 2560,
        quality: Int = 90,
    ): File

    /** System consent dialog to delete [photo] (MediaStore.createDeleteRequest). */
    fun deleteRequest(photo: Photo): PendingIntent

    /** System consent dialog for write access to [photo] (MediaStore.createWriteRequest), needed before [move]. */
    fun writeRequest(photo: Photo): PendingIntent

    /** Moves [photo] into [relativePath] (for example `Pictures/Guten Morgen/`) after write access was granted. */
    suspend fun move(
        photo: Photo,
        relativePath: String,
    ): Boolean
}
