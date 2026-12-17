package errors

import (
	"bytes"
	"encoding/xml"
	"net/http"
	"testing"
)

func TestMarshal(t *testing.T) {
	msg := "<script>alert(1)</script> & \"'"
	b, err := Marshal(http.StatusBadRequest, msg, "<Depth>", "<code>")
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(b, []byte("<script>")) || !bytes.Contains(b, []byte("&lt;script&gt;")) {
		t.Fatalf("message not escaped: %s", b)
	}
	var e struct {
		Exception string `xml:"exception"`
		Message   string `xml:"message"`
		ErrorCode string `xml:"errorcode"`
		Header    string `xml:"header"`
	}
	if err := xml.Unmarshal(b, &e); err != nil {
		t.Fatalf("not well-formed: %v: %s", err, b)
	}
	if e.Exception != "Sabre\\DAV\\Exception\\BadRequest" || e.Message != msg || e.Header != "<Depth>" || e.ErrorCode != "<code>" {
		t.Fatalf("round trip mismatch: %+v", e)
	}

	b, _ = Marshal(http.StatusNotFound, "m", "", "")
	if bytes.Contains(b, []byte("s:header")) {
		t.Fatalf("empty header rendered: %s", b)
	}
}

// The body must stay byte-identical to the previous xml.Marshal output for plain messages.
func TestMarshalMatchesEncodingXML(t *testing.T) {
	for _, h := range []string{"", "Destination"} {
		want, _ := xml.Marshal(&ErrorXML{Xmlnsd: "DAV", Xmlnss: "http://sabredav.org/ns", Exception: sabreException[http.StatusConflict], Message: "a <b> & 'c'", Header: h, ErrorCode: "x"})
		got, _ := Marshal(http.StatusConflict, "a <b> & 'c'", h, "x")
		if string(got) != xml.Header+string(want) {
			t.Fatalf("got  %s\nwant %s%s", got, xml.Header, want)
		}
	}
}
