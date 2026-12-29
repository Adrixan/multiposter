package org.aufner.multiposter.ui

import org.aufner.multiposter.settings.RecipientList

/** Members of [list] that the picker currently shows (loaded and linked). */
fun availableListKeys(
    list: RecipientList,
    loadedKeys: Set<String>,
): Set<String> = list.keys.intersect(loadedKeys)

/** A chip is active when all its available targets are ticked; without available targets it is never active. */
fun isRecipientListActive(
    list: RecipientList,
    loadedKeys: Set<String>,
    selectedKeys: Set<String>,
): Boolean {
    val available = availableListKeys(list, loadedKeys)
    return available.isNotEmpty() && selectedKeys.containsAll(available)
}

/**
 * One chip tap: tick every available member, or untick them when the list is already active. Members that
 * belong to another active list stay ticked. Storage is never changed here.
 */
fun toggledListSelection(
    list: RecipientList,
    lists: List<RecipientList>,
    loadedKeys: Set<String>,
    selectedKeys: Set<String>,
): Set<String> {
    val available = availableListKeys(list, loadedKeys)
    return when {
        available.isEmpty() -> {
            selectedKeys
        }

        !isRecipientListActive(list, loadedKeys, selectedKeys) -> {
            selectedKeys + available
        }

        else -> {
            val protectedKeys =
                lists
                    .filter { it.id != list.id && isRecipientListActive(it, loadedKeys, selectedKeys) }
                    .flatMapTo(mutableSetOf()) { it.keys }
            selectedKeys - (available - protectedKeys)
        }
    }
}
