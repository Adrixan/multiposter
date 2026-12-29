package org.aufner.multiposter.fakes

import android.app.PendingIntent
import android.net.Uri
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableSharedFlow
import org.aufner.multiposter.domain.Photo
import org.aufner.multiposter.domain.PhotoFolder
import org.aufner.multiposter.domain.PhotoRepository
import java.io.File
import java.nio.file.Files

class FakePhotoRepository : PhotoRepository {
    private val changeEvents = MutableSharedFlow<Unit>(extraBufferCapacity = 64)
    override val changes: Flow<Unit> = changeEvents

    val preparedFiles = mutableListOf<File>()
    val moveCalls = mutableListOf<Pair<Photo, String>>()
    var photos: List<Photo> = emptyList()
    var photosByFolder: Map<Long, List<Photo>> = emptyMap()
    var folders: List<PhotoFolder> = emptyList()
    var resolvedPhoto: Photo? = null
    var loadError: Throwable? = null
    var prepareError: Throwable? = null
    var onRecentPhotos: (suspend (Int, Long?, Long?) -> List<Photo>)? = null
    var onFolders: (suspend () -> List<PhotoFolder>)? = null

    fun emitChange() {
        changeEvents.tryEmit(Unit)
    }

    override suspend fun recentPhotos(
        limit: Int,
        folderId: Long?,
        sinceMillis: Long?,
    ): List<Photo> {
        loadError?.let { throw it }
        onRecentPhotos?.let { return it(limit, folderId, sinceMillis) }
        val source = if (folderId == null) photos else photosByFolder[folderId].orEmpty()
        val filtered =
            if (sinceMillis == null) {
                source
            } else {
                source.filter { it.dateTakenMillis >= sinceMillis }
            }
        return filtered.take(limit)
    }

    override suspend fun folders(): List<PhotoFolder> {
        loadError?.let { throw it }
        onFolders?.let { return it() }
        return folders
    }

    override suspend fun resolveShared(uri: Uri): Photo? = resolvedPhoto

    override suspend fun prepareJpeg(
        source: Uri,
        maxEdgePx: Int,
        quality: Int,
    ): File {
        prepareError?.let { throw it }
        val file = Files.createTempFile("multiposter-test-", ".jpg").toFile()
        preparedFiles += file
        return file
    }

    override fun deleteRequest(photo: Photo): PendingIntent = error("Not used by view-model tests")

    override fun writeRequest(photo: Photo): PendingIntent = error("Not used by view-model tests")

    override suspend fun move(
        photo: Photo,
        relativePath: String,
    ): Boolean {
        moveCalls += photo to relativePath
        return true
    }
}
