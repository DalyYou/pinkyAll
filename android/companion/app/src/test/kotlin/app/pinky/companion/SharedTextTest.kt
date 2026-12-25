package app.pinky.companion

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class SharedTextTest {

    @Test
    fun aTextWithinTheLimitStaysWhole() {
        assertNull(SharedText.cut("", 3))
        assertNull(SharedText.cut("abc", 3))
        assertNull(SharedText.cut("😀😀😀", 3))
    }

    @Test
    fun aLongerOneIsCutBetweenCharacters() {
        assertEquals("abc", SharedText.cut("abcd", 3))
        assertEquals("a😀b", SharedText.cut("a😀b😀", 3))
        assertEquals("ab😀", SharedText.cut("ab😀c", 3))
    }
}
