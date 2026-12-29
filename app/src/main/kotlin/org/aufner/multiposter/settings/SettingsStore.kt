package org.aufner.multiposter.settings

import android.content.Context
import androidx.datastore.core.CorruptionException
import androidx.datastore.core.DataStore
import androidx.datastore.core.DataStoreFactory
import androidx.datastore.core.Serializer
import androidx.datastore.core.handlers.ReplaceFileCorruptionHandler
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.first
import kotlinx.serialization.Serializable
import kotlinx.serialization.SerializationException
import kotlinx.serialization.descriptors.PrimitiveKind
import kotlinx.serialization.descriptors.PrimitiveSerialDescriptor
import kotlinx.serialization.encoding.Decoder
import kotlinx.serialization.encoding.Encoder
import kotlinx.serialization.json.Json
import org.aufner.multiposter.domain.AfterSend
import java.io.File
import java.io.InputStream
import java.io.OutputStream
import java.util.UUID
import java.util.WeakHashMap

private const val MAX_RECENT_GALLERY_FOLDERS = 5

@Serializable
data class Settings(
    val caption: String = "Guten Morgen!",
    val selectedKeys: Set<String> = emptySet(),
    val defaultKeys: Set<String> = emptySet(),
    @Serializable(with = AfterSendSerializer::class)
    val afterSend: AfterSend = AfterSend.ASK,
    val moveFolder: String = "Pictures/Guten Morgen/",
    val galleryFolderId: Long? = null,
    val recentGalleryFolderIds: List<Long> = emptyList(),
    val recipientLists: List<RecipientList> = emptyList(),
)

class SettingsStore(
    file: File,
    scope: CoroutineScope = CoroutineScope(SupervisorJob() + Dispatchers.IO),
) {
    private val dataStore: DataStore<Settings> =
        DataStoreFactory.create(
            serializer = SettingsSerializer,
            corruptionHandler = ReplaceFileCorruptionHandler { Settings() },
            scope = scope,
            produceFile = {
                file.parentFile?.mkdirs()
                file
            },
        )

    val settings: Flow<Settings> = dataStore.data

    suspend fun current(): Settings = settings.first()

    suspend fun updateCaption(caption: String) {
        dataStore.updateData { it.copy(caption = caption) }
    }

    suspend fun updateSelectedKeys(selectedKeys: Set<String>) {
        dataStore.updateData { it.copy(selectedKeys = selectedKeys) }
    }

    suspend fun updateDefaultKeys(defaultKeys: Set<String>) {
        dataStore.updateData { it.copy(defaultKeys = defaultKeys) }
    }

    /** Stars a target as a default or removes its star; the settings flow refreshes the picker. */
    suspend fun toggleDefaultKey(key: String) {
        dataStore.updateData {
            it.copy(defaultKeys = if (it.defaultKeys.contains(key)) it.defaultKeys - key else it.defaultKeys + key)
        }
    }

    /**
     * Saves a new recipient list atomically. The name is trimmed, 1 to 40 characters and unique ignoring
     * case; violations throw [IllegalArgumentException] and leave the store unchanged.
     */
    suspend fun saveRecipientList(
        name: String,
        keys: Set<String>,
    ) {
        val normalized = requireNotNull(normalizeRecipientListName(name)) { "Invalid recipient list name." }
        dataStore.updateData { current ->
            require(findRecipientListByName(current.recipientLists, normalized) == null) {
                "Duplicate recipient list name."
            }
            current.copy(
                recipientLists =
                    current.recipientLists + RecipientList(UUID.randomUUID().toString(), normalized, keys),
            )
        }
    }

    /** Renames a list atomically, keeping id and members; unknown ids are a no-op. */
    suspend fun renameRecipientList(
        id: String,
        name: String,
    ) {
        val normalized = requireNotNull(normalizeRecipientListName(name)) { "Invalid recipient list name." }
        dataStore.updateData { current ->
            require(current.recipientLists.none { it.id != id && it.name.equals(normalized, ignoreCase = true) }) {
                "Duplicate recipient list name."
            }
            current.copy(
                recipientLists = current.recipientLists.map { if (it.id == id) it.copy(name = normalized) else it },
            )
        }
    }

    /** Replaces the members atomically, keeping id and name; unknown ids are a no-op. */
    suspend fun replaceRecipientListMembers(
        id: String,
        keys: Set<String>,
    ) {
        dataStore.updateData { current ->
            current.copy(recipientLists = current.recipientLists.map { if (it.id == id) it.copy(keys = keys) else it })
        }
    }

    /** Deletes a list atomically; the targets themselves are untouched. */
    suspend fun deleteRecipientList(id: String) {
        dataStore.updateData { current ->
            current.copy(recipientLists = current.recipientLists.filterNot { it.id == id })
        }
    }

    suspend fun updateAfterSend(afterSend: AfterSend) {
        dataStore.updateData { it.copy(afterSend = afterSend) }
    }

    suspend fun updateMoveFolder(moveFolder: String) {
        val normalized = requireNotNull(normalizeMoveFolder(moveFolder)) { "Invalid move folder." }
        dataStore.updateData { it.copy(moveFolder = normalized) }
    }

    suspend fun updateGalleryFolder(folderId: Long?) {
        dataStore.updateData { current ->
            current.copy(
                galleryFolderId = folderId,
                recentGalleryFolderIds = recordRecentFolderId(current.recentGalleryFolderIds, folderId),
            )
        }
    }
}

internal fun recordRecentFolderId(
    existing: List<Long>,
    folderId: Long?,
    maxCount: Int = MAX_RECENT_GALLERY_FOLDERS,
): List<Long> {
    if (folderId == null) return existing.distinct().take(maxCount)
    return buildList(maxCount) {
        add(folderId)
        for (id in existing) {
            if (id != folderId && size < maxCount) {
                add(id)
            }
        }
    }
}

object SettingsStoreProvider {
    private val stores = WeakHashMap<Context, SettingsStore>()

    fun get(context: Context): SettingsStore =
        synchronized(stores) {
            val applicationContext = context.applicationContext
            stores.getOrPut(applicationContext) {
                SettingsStore(File(applicationContext.filesDir, "datastore/settings.json"))
            }
        }
}

fun normalizeMoveFolder(folder: String): String? {
    val trimmed = folder.trim()
    if ((!trimmed.startsWith("Pictures/") && !trimmed.startsWith("DCIM/")) || ".." in trimmed) {
        return null
    }
    return trimmed.trimEnd('/') + "/"
}

private object SettingsSerializer : Serializer<Settings> {
    private val json = Json

    override val defaultValue: Settings = Settings()

    override suspend fun readFrom(input: InputStream): Settings =
        try {
            json.decodeFromString(Settings.serializer(), input.readBytes().decodeToString())
        } catch (exception: SerializationException) {
            throw CorruptionException("Settings file is corrupt.", exception)
        }

    override suspend fun writeTo(
        t: Settings,
        output: OutputStream,
    ) {
        output.write(json.encodeToString(Settings.serializer(), t).encodeToByteArray())
    }
}

private object AfterSendSerializer : kotlinx.serialization.KSerializer<AfterSend> {
    override val descriptor = PrimitiveSerialDescriptor("AfterSend", PrimitiveKind.STRING)

    override fun deserialize(decoder: Decoder): AfterSend =
        try {
            AfterSend.valueOf(decoder.decodeString())
        } catch (exception: IllegalArgumentException) {
            throw SerializationException("Unknown after-send setting.", exception)
        }

    override fun serialize(
        encoder: Encoder,
        value: AfterSend,
    ) {
        encoder.encodeString(value.name)
    }
}
