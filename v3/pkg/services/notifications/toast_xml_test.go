package notifications

import (
	"encoding/xml"
	"testing"
	"unicode/utf16"
	"unicode/utf8"
)

func TestEncodeToastXMLForHString(t *testing.T) {
	type text struct {
		XMLName xml.Name `xml:"text"`
		Title   string   `xml:"title,attr"`
		Body    string   `xml:",chardata"`
	}
	for _, input := range []text{
		{Title: "通知", Body: "你好啊"},
		{Title: "通知🐶", Body: "你好啊🐶 & <xml> &#x1F436;"},
		{Title: "👩‍💻", Body: "𠮷🇨🇳"},
	} {
		serialized, err := xml.Marshal(input)
		if err != nil {
			t.Fatal(err)
		}
		original := xml.Header + string(serialized)
		encoded := encodeToastXMLForHString(original)
		if len(utf16.Encode([]rune(encoded))) != utf8.RuneCountInString(encoded) {
			t.Fatalf("HSTRING length mismatch remains: %s", encoded)
		}
		var decoded text
		if err := xml.Unmarshal([]byte(encoded), &decoded); err != nil {
			t.Fatal(err)
		}
		if decoded.Title != input.Title || decoded.Body != input.Body {
			t.Fatalf("XML text changed: got %+v, want %+v", decoded, input)
		}
		if input.Body == "你好啊" && encoded != original {
			t.Fatal("ordinary BMP text must remain unchanged")
		}
	}
}
