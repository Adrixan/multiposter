package org.aufner.multiposter.settings

import kotlinx.serialization.Serializable

/**
 * A named set of picker targets ("Verteiler"). [id] is a stable UUID, [keys] holds target keys
 * (`Network:id`) across networks. Members that are temporarily unavailable stay in [keys].
 */
@Serializable
data class RecipientList(
    val id: String,
    val name: String,
    val keys: Set<String>,
)

const val MAX_RECIPIENT_LIST_NAME_LENGTH = 40

/** Trims and checks the length; null when the name is blank or too long. */
fun normalizeRecipientListName(raw: String): String? {
    val trimmed = raw.trim()
    return trimmed.takeIf { it.isNotEmpty() && trimmed.length <= MAX_RECIPIENT_LIST_NAME_LENGTH }
}

/** Names are unique ignoring case. */
fun findRecipientListByName(
    lists: List<RecipientList>,
    name: String,
): RecipientList? = lists.firstOrNull { it.name.equals(name, ignoreCase = true) }
