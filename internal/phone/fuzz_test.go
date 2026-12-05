package phone

import (
	"bytes"
	"encoding/base64"
	"net/http"
	"strings"
	"testing"
)

// FuzzFrame feeds the outside input a frame depends on: the page's width
// (from the phone) and the screenshot's imageData (from OBS). The View never
// panics: it answers the decoded picture (200) or an error (503).
func FuzzFrame(f *testing.F) {
	f.Add("390", jpegData([]byte("JPEG1")))
	f.Add("", jpegData([]byte("\xff\xd8\xff\xe0JFIF")))
	f.Add("4097", "data:image/jpg;base64,")
	f.Add("-1", "no comma at all")
	f.Add("abc", "data:image/jpg;base64,!!!not base64!!!")
	f.Add("0", "")
	f.Add("99999999999999999999", ",")
	f.Add("7", "data:image/jpg;base64,SlBFRw") // missing padding
	f.Add("390", "data:image/jpg;base64,SlBF,Rw==")
	f.Fuzz(func(t *testing.T, width, imageData string) {
		obs := &fakeOBS{}
		obs.set(func(obs *fakeOBS) { obs.imageData = &imageData })
		test := newHarness(t, obs, "")
		recorder := test.frame(t, width)
		_, encoded, found := strings.Cut(imageData, ",")
		want, err := base64.StdEncoding.DecodeString(encoded)
		valid := found && err == nil
		switch recorder.Code {
		case http.StatusOK:
			if !valid {
				t.Fatalf("imageData %q is not a base64 data URL, yet the frame is 200 %q", imageData, recorder.Body.Bytes())
			}
			if !bytes.Equal(recorder.Body.Bytes(), want) {
				t.Fatalf("frame = %q, want the decoded picture %q", recorder.Body.Bytes(), want)
			}
		case http.StatusServiceUnavailable:
			if valid && len(want) > 0 {
				t.Fatalf("frame = 503 %q for a valid picture %q", recorder.Body.String(), want)
			}
		default:
			t.Fatalf("frame = %d %q, want 200 or 503", recorder.Code, recorder.Body.String())
		}
	})
}
