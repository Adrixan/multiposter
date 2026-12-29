package org.aufner.multiposter.domain

import java.io.File

/**
 * One network's client. Implementations run blocking network work on their own dispatcher; every call may
 * be cancelled. Implemented by the gocore adapter (GoMessenger) and by fakes in tests and previews.
 */
interface Messenger {
    val network: Network

    /** True when a session exists and the account is signed in. */
    suspend fun isLinked(): Boolean

    /** Server-specific limit, if available. */
    suspend fun captionLimit(): Int? = null

    /** Available targets, sorted by title. */
    suspend fun listGroups(): List<ChatTarget>

    /** Posts [jpeg] with [caption] to [target]. Never throws for network or protocol errors: returns Failed. */
    suspend fun sendPhoto(
        target: ChatTarget,
        jpeg: File,
        caption: String,
    ): SendOutcome
}
