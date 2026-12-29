package injection

import (
	"testing"
	"unicode/utf16"
)

func TestUnicodeUnitsPreservePersianEnglishPunctuationAndNewlines(t *testing.T) {
	text := "سلام, VoiceType!\nnext line 🙂"
	units := unicodeUnits(text)
	if got := string(utf16.Decode(units)); got != text {
		t.Fatalf("UTF-16 round trip = %q, want %q", got, text)
	}
	newline := false
	surrogatePair := false
	for i, unit := range units {
		newline = newline || unit == '\n'
		if 0xD800 <= unit && unit <= 0xDBFF && i+1 < len(units) && 0xDC00 <= units[i+1] && units[i+1] <= 0xDFFF {
			surrogatePair = true
		}
	}
	if !newline || !surrogatePair {
		t.Fatalf("UTF-16 units did not include newline and supplementary-character pair: %v", units)
	}
}
