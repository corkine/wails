package notifications

import (
	"encoding/xml"
	"testing"

	"github.com/go-ole/go-ole"
)

// Test the actual XML passed through go-ole's WinRT string boundary.
func TestWindowsToastXMLPreservesEmoji(t *testing.T) {
	options := NotificationOptions{ID: "emoji", Title: "通知🐶", Body: "你好啊🐶 & <xml> 👩‍💻"}
	notifier := &windowsNotifier{}
	payload, err := notifier.encodePayload(DefaultActionIdentifier, options)
	if err != nil {
		t.Fatal(err)
	}
	document, err := notifier.buildToastXML(options, nil, payload)
	if err != nil {
		t.Fatal(err)
	}
	h, err := ole.NewHString(document)
	if err != nil {
		t.Fatal(err)
	}
	defer ole.DeleteHString(h)
	var toast toastDoc
	if err := xml.Unmarshal([]byte(h.String()), &toast); err != nil {
		t.Fatal(err)
	}
	texts := toast.Visual.Binding.Texts
	if len(texts) != 2 || texts[0].Value != options.Title || texts[1].Value != options.Body {
		t.Fatalf("incorrect notification text: %+v", texts)
	}
}
