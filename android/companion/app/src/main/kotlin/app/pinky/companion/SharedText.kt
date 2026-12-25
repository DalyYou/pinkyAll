package app.pinky.companion

/** Cuts a text shared with a task to what Pinky's core takes. */
object SharedText {
    /**
     * The first max characters of text, or null when it has no more. They
     * are counted as the core counts them, in code points: an emoji is one,
     * though two in a Kotlin string, and is never cut in half.
     */
    fun cut(text: String, max: Int): String? =
        if (text.codePointCount(0, text.length) <= max) null else text.substring(0, text.offsetByCodePoints(0, max))
}
