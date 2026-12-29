package org.aufner.multiposter.ui

import org.aufner.multiposter.domain.PhotoFolder
import java.text.Collator
import java.text.Normalizer
import java.util.Locale

internal const val MAX_RECENT_FOLDERS = 5

enum class FolderSortOrder {
    NEWEST_FIRST,
    ALPHABETICAL,
}

internal fun resolveRecentFolders(
    recentIds: List<Long>,
    folders: List<PhotoFolder>,
    maxCount: Int = MAX_RECENT_FOLDERS,
): List<PhotoFolder> {
    if (maxCount <= 0 || recentIds.isEmpty() || folders.isEmpty()) return emptyList()
    val byId = folders.associateBy { it.id }
    val seen = HashSet<Long>()
    return buildList(maxCount) {
        for (id in recentIds) {
            if (seen.add(id)) {
                byId[id]?.let(::add)
                if (size >= maxCount) break
            }
        }
    }
}

internal fun normalizeSearchText(text: String): String {
    val decomposed = Normalizer.normalize(text, Normalizer.Form.NFD)
    val stripped =
        buildString(decomposed.length) {
            for (ch in decomposed) {
                if (Character.getType(ch) != Character.NON_SPACING_MARK.toInt()) {
                    append(ch)
                }
            }
        }
    return stripped.lowercase(Locale.ROOT).replace("ß", "ss")
}

internal fun filterFolders(
    folders: List<PhotoFolder>,
    query: String,
    unnamedLabel: String = "",
): List<PhotoFolder> {
    val normalizedQuery = normalizeSearchText(query.trim())
    if (normalizedQuery.isEmpty()) return folders
    return folders.filter { folder ->
        val displayName = folder.name.ifBlank { unnamedLabel }
        normalizeSearchText(displayName).contains(normalizedQuery) ||
            normalizeSearchText(folder.relativePath).contains(normalizedQuery)
    }
}

internal fun sortFolders(
    folders: List<PhotoFolder>,
    order: FolderSortOrder,
    unnamedLabel: String = "",
): List<PhotoFolder> =
    when (order) {
        FolderSortOrder.NEWEST_FIRST -> {
            folders.sortedByDescending { it.newestDateMillis }
        }

        FolderSortOrder.ALPHABETICAL -> {
            val collator = Collator.getInstance(Locale.GERMAN).apply { strength = Collator.PRIMARY }
            folders.sortedWith { a, b ->
                val nameA = a.name.ifBlank { unnamedLabel }
                val nameB = b.name.ifBlank { unnamedLabel }
                val byName = collator.compare(nameA, nameB)
                if (byName != 0) {
                    byName
                } else {
                    val byPath = collator.compare(a.relativePath, b.relativePath)
                    if (byPath != 0) byPath else a.id.compareTo(b.id)
                }
            }
        }
    }
