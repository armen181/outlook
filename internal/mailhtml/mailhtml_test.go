package mailhtml

import "testing"

func TestText(t *testing.T) {
	tests := []struct{ name, in, want string }{
		{"paragraphs, entities and hidden parts",
			"<html><head><style>p{color:red}</style></head><body><p>Fish &amp; chips</p><script>x()</script>5 &lt; 6<br>end</body></html>",
			"Fish & chips\n5 < 6\nend"},
		{"lines wrapped by Outlook", "<p>Please see the\r\n<a href=\"x\">contract</a>\r\nand sign it</p>", "Please see the contract and sign it"},
		{"word split by formatting", "un<b>believ</b>able", "unbelievable"},
		{"head without an end tag", "<head><title>T</title><body><p>Hello</p>", "Hello"},
		{"no body tag", "<head><meta charset=utf-8><style>a{}</style><p>Hello", "Hello"},
		{"comments", "a<!-- <p>hidden</p> -->b", "ab"},
		{"table cells", "<table><tr><td>North</td><td>12</td></tr><tr><td>South</td><td>9</td></tr></table>", "North 12\nSouth 9"},
		{"plain", "just text", "just text"},
		{"unfinished tag", "text <b", "text"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Text(tt.in); got != tt.want {
				t.Errorf("Text(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

func TestReplacePictures(t *testing.T) {
	pictures := map[string]string{"image1": "ONE", "image10": "TEN", "a@b": "AT"}
	tests := []struct{ name, in, want string }{
		{"one id is the start of another", `<img src="cid:image1"><img src="cid:image10">`, `<img src="ONE"><img src="TEN">`},
		{"escaped id", `<img src='cid:a%40b'>`, `<img src='AT'>`},
		{"in a style", `<td style="background:url(cid:image1)">`, `<td style="background:url(ONE)">`},
		{"unknown id", `<img src="cid:gone"> placid:text`, `<img src="cid:gone"> placid:text`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ReplacePictures(tt.in, pictures); got != tt.want {
				t.Errorf("ReplacePictures(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

func TestPictureIDs(t *testing.T) {
	got := PictureIDs(`<img src="cid:a%40b"><img src="CID:x&amp;y"><td style="background:url(cid:bg)"><img src="cid:bg"> placid:no`)
	if len(got) != 3 || !got["a@b"] || !got["x&y"] || !got["bg"] {
		t.Errorf("PictureIDs = %v", got)
	}
	if got := PictureID("<a%40b> "); got != "a@b" {
		t.Errorf("PictureID = %q", got)
	}
}

func TestPictureType(t *testing.T) {
	for in, want := range map[string]string{
		"image/PNG": "image/png", "image/jpeg; name=a.jpg": "image/jpeg", "image/svg+xml": "", `image/png" onerror="x`: "", "text/html": "",
	} {
		if got, ok := PictureType(in); got != want || ok != (want != "") {
			t.Errorf("PictureType(%q) = %q, %v; want %q", in, got, ok, want)
		}
	}
}
