package notifications

import (
	"fmt"
	"strings"
)

// encodeToastXMLForHString preserves supplementary Unicode characters as XML
// character references. go-ole v1.3.0 NewHString passes the rune count instead
// of the UTF-16 code unit count to WindowsCreateString, truncating XML that
// contains non-BMP characters. After XML serialization, the references safely
// round-trip through WinRT's XML parser without requiring surrogate pairs in
// the input HSTRING.
func encodeToastXMLForHString(document string) string {
	first := strings.IndexFunc(document, func(r rune) bool { return r > 0xffff })
	if first < 0 {
		return document
	}
	var result strings.Builder
	result.Grow(len(document))
	result.WriteString(document[:first])
	for _, r := range document[first:] {
		if r > 0xffff {
			fmt.Fprintf(&result, "&#x%X;", r)
		} else {
			result.WriteRune(r)
		}
	}
	return result.String()
}
