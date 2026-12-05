package phone

import (
	"encoding/base64"
	"encoding/binary"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// The page's behaviour runs in the phone's browser, which no test here can
// drive; these tests pin the marks of each task in the page's source. The
// Live check proves the page works.

// tapPrompt is what the page shows while the keep-awake video is not playing.
const tapPrompt = "Tap to keep the screen on"

var (
	scriptBlock = regexp.MustCompile(`(?is)<script\b[^>]*>(.*?)</script>`)
	styleBlock  = regexp.MustCompile(`(?is)<style\b[^>]*>.*?</style>`)
	dataURL     = regexp.MustCompile(`data:[^"'\s)]*`)
	videoTag    = regexp.MustCompile(`(?is)<video\b([^>]*)>`)
	idAttribute = regexp.MustCompile(`(?i)\bid\s*=\s*["']([^"']+)["']`)
)

// servedPage returns the page as a phone gets it.
func servedPage(t *testing.T) string {
	t.Helper()
	recorder := newHarness(t, nil, "").get(t, pagePath)
	if recorder.Code != 200 {
		t.Fatalf("GET %s = %d, want 200", pagePath, recorder.Code)
	}
	return recorder.Body.String()
}

// withoutData is page with every data: URL cut out, so the base64 of the
// inline video cannot match a mark by chance.
func withoutData(page string) string {
	return dataURL.ReplaceAllString(page, "data:")
}

// script is the text of every <script> in page.
func script(page string) string {
	var text strings.Builder
	for _, match := range scriptBlock.FindAllStringSubmatch(page, -1) {
		text.WriteString(match[1])
		text.WriteString("\n")
	}
	return text.String()
}

// markup is page without its scripts and styles.
func markup(page string) string {
	return styleBlock.ReplaceAllString(scriptBlock.ReplaceAllString(page, ""), "")
}

// milliseconds is duration as the number the page's script uses.
func milliseconds(t *testing.T, name string, ms int64) *regexp.Regexp {
	t.Helper()
	if ms <= 0 {
		t.Fatalf("%s = %dms, want a positive number of milliseconds", name, ms)
	}
	return regexp.MustCompile(`(^|[^\w.])` + strconv.FormatInt(ms, 10) + `($|[^\w.%])`)
}

func TestPageRefreshesTheFrameAtThePageInterval(t *testing.T) {
	page := withoutData(servedPage(t))
	code := script(page)
	if code == "" {
		t.Fatal("page has no <script>")
	}
	required := []struct {
		pattern, why string
	}{
		{`frame\.jpg`, "it loads the frame"},
		{`width=`, "it asks for a frame as wide as the phone"},
		{`innerWidth`, "it measures the phone's width"},
		{`devicePixelRatio`, "it asks for the phone's physical pixels"},
		{`If-None-Match`, "it sends the last ETag, so an unchanged frame is a 304"},
		{`setTimeout`, "the next request is planned after the last one ends: one at a time"},
		{`performance\.now\(\)|Date\.now\(\)`, "the interval counts the request's own time, so it reads a clock"},
		{`visibilitychange`, "it pauses while hidden and resumes when shown"},
		{`document\.hidden|visibilityState`, "it asks nothing while hidden"},
		{`textContent`, "errors are shown as text"},
	}
	for _, want := range required {
		if !regexp.MustCompile(want.pattern).MatchString(code) {
			t.Errorf("page's script lacks %s: %s", want.pattern, want.why)
		}
	}
	if !milliseconds(t, "refreshEvery", refreshEvery.Milliseconds()).MatchString(code) {
		t.Errorf("page's script lacks %d: it asks every refreshEvery (%v)", refreshEvery.Milliseconds(), refreshEvery)
	}
	if !milliseconds(t, "retryEvery", retryEvery.Milliseconds()).MatchString(code) {
		t.Errorf("page's script lacks %d: after an error it asks every retryEvery (%v)", retryEvery.Milliseconds(), retryEvery)
	}
	forbidden := []struct{ text, why string }{
		{"setInterval", "an interval can stack requests; one request at a time"},
		{"innerHTML", "error text from OBS must not be parsed as HTML"},
		{"outerHTML", "error text from OBS must not be parsed as HTML"},
		{"insertAdjacentHTML", "error text from OBS must not be parsed as HTML"},
	}
	for _, bad := range forbidden {
		if strings.Contains(page, bad.text) {
			t.Errorf("page contains %q: %s", bad.text, bad.why)
		}
	}
}

// The rate is a one-place change: refreshEvery and retryEvery in view.go. The
// page's source (page.html) takes them from there and writes neither number
// itself.
func TestPageRateIsSetOnlyInGo(t *testing.T) {
	source, err := os.ReadFile("page.html")
	if err != nil {
		t.Fatalf("read the page's source: %v", err)
	}
	text := withoutData(string(source))
	for _, number := range []struct {
		name string
		ms   int64
	}{
		{"refreshEvery", refreshEvery.Milliseconds()},
		{"retryEvery", retryEvery.Milliseconds()},
	} {
		if milliseconds(t, number.name, number.ms).MatchString(text) {
			t.Errorf("page.html writes %d itself; take it from %s in view.go, so the rate is changed in one place", number.ms, number.name)
		}
	}
}

func TestPageIsBlackAndSelfContained(t *testing.T) {
	page := servedPage(t)
	if !regexp.MustCompile(`background(-color)?\s*:\s*(#000\b|#000000|black)`).MatchString(page) {
		t.Error("page background is not black")
	}
	// Only the page and frame.jpg are served, so everything else the page
	// needs (the video too) is inline.
	for _, match := range regexp.MustCompile(`\b(?:src|href)\s*=\s*["']([^"']*)["']`).FindAllStringSubmatch(page, -1) {
		if !strings.HasPrefix(match[1], "data:") {
			t.Errorf("page refers to %q, which is not served; inline it as a data: URL", match[1])
		}
	}
}

// WebKit keeps the display on only for a video that plays, is not looped, is
// not muted and has an audio track; iOS starts such a video only on a tap.
func TestPageKeepsTheScreenOnWithAnUnmutedVideoStartedByATap(t *testing.T) {
	page := withoutData(servedPage(t))
	tags := videoTag.FindAllStringSubmatch(page, -1)
	if len(tags) != 1 {
		t.Fatalf("page has %d <video> tags, want 1", len(tags))
	}
	attributes := " " + strings.ToLower(tags[0][1]) + " "
	for _, name := range []string{"muted", "loop"} {
		if regexp.MustCompile(`\s` + name + `(\s|=|/|$)`).MatchString(attributes) {
			t.Errorf("the video has the %s attribute: WebKit lets the phone lock for a muted or looped video", name)
		}
	}
	if !regexp.MustCompile(`\splaysinline(\s|=|/|$)`).MatchString(attributes) {
		t.Error("the video lacks playsinline: iOS would play it full screen")
	}

	code := script(page)
	required := []struct{ pattern, why string }{
		{`\.play\(`, "the page starts the video"},
		{`addEventListener\(\s*["'](click|touchend|pointerup)["']|\.on(click|touchend|pointerup)\s*=`,
			"a tap starts it (iOS refuses unmuted autoplay)"},
		{`["']timeupdate["']|\.ontimeupdate\s*=`, "it watches the video's time to restart it before the end"},
		{`\.currentTime\s*=[^=]`, "it restarts the video by seeking back, not by looping"},
		{`["']pause["']|\.onpause\s*=`, "it notices when the video stops, to ask for a tap again"},
		{`["']playing["']|["']play["']|\.onplay(ing)?\s*=`, "it notices when the video plays, to hide the prompt"},
	}
	for _, want := range required {
		if !regexp.MustCompile(want.pattern).MatchString(code) {
			t.Errorf("page's script lacks %s: %s", want.pattern, want.why)
		}
	}
	forbidden := []struct{ pattern, why string }{
		{`\.(muted|defaultMuted|loop)\s*=\s*(true|!0|1)\b`, "a muted or looped video lets the phone lock"},
		{`(set|toggle)Attribute\(\s*["'](muted|loop)["']`, "a muted or looped video lets the phone lock"},
		{`(?i)wakeLock`, "the Wake Lock API needs HTTPS; the page is plain HTTP"},
	}
	for _, bad := range forbidden {
		if regexp.MustCompile(bad.pattern).MatchString(code) {
			t.Errorf("page's script matches %s: %s", bad.pattern, bad.why)
		}
	}
}

// The tap prompt and the frame's status are separate elements: neither
// overwrites the other, and the prompt never takes the place of an error.
func TestPageShowsTheTapPromptApartFromTheFrameStatus(t *testing.T) {
	page := withoutData(servedPage(t))
	if got := strings.Count(page, tapPrompt); got != 1 {
		t.Fatalf("page says %q %d times, want once, in its own element", tapPrompt, got)
	}
	html := markup(page)
	opening := regexp.MustCompile(`(?is)<(\w+)\b([^>]*)>\s*` + regexp.QuoteMeta(tapPrompt)).FindStringSubmatch(html)
	if opening == nil {
		t.Fatalf("page's markup has no element whose text is %q (the script must not write it)", tapPrompt)
	}
	id := idAttribute.FindStringSubmatch(opening[2])
	if id == nil {
		t.Fatalf("the element saying %q (<%s%s>) has no id, so the script cannot show and hide it", tapPrompt, opening[1], opening[2])
	}
	prompt := id[1]
	if regexp.MustCompile(`(?i)\shidden(\s|=|/|$)`).MatchString(" " + opening[2] + " ") {
		t.Errorf("the prompt starts hidden: it must show before the first tap")
	}

	code := script(page)
	elements := map[string]string{} // script variable -> element id
	for _, match := range regexp.MustCompile(`(\w+)\s*=\s*document\.getElementById\(\s*["']([^"']+)["']\s*\)`).FindAllStringSubmatch(code, -1) {
		elements[match[1]] = match[2]
	}
	var written []string // ids whose text the script sets
	for _, match := range regexp.MustCompile(`(?:(\w+)|document\.getElementById\(\s*["']([^"']+)["']\s*\))\.textContent\s*=[^=]`).FindAllStringSubmatch(code, -1) {
		target := match[2]
		if target == "" {
			target = elements[match[1]]
		}
		if target != "" {
			written = append(written, target)
		}
	}
	if len(written) == 0 {
		t.Fatal("the script sets no element's textContent by id: the frame's status (errors) must be text in an element of its own")
	}
	for _, target := range written {
		if target == prompt {
			t.Errorf("the script writes the text of #%s, the tap prompt: the frame's status would overwrite it", prompt)
		}
	}
}

// track is what the test reads of one track of an MP4 file.
type track struct {
	handler  string // "vide", "soun", ...
	enabled  bool
	samples  uint32
	duration uint64
}

// mp4Tracks reads the tracks of an MP4 file (ISO BMFF boxes).
func mp4Tracks(t *testing.T, data []byte) []track {
	t.Helper()
	var tracks []track
	var walk func(data []byte, current *track)
	walk = func(data []byte, current *track) {
		for len(data) >= 8 {
			size := uint64(binary.BigEndian.Uint32(data))
			kind := string(data[4:8])
			header := uint64(8)
			switch size {
			case 0:
				size = uint64(len(data))
			case 1:
				if len(data) < 16 {
					t.Fatalf("MP4 box %q is cut short", kind)
				}
				size, header = binary.BigEndian.Uint64(data[8:]), 16
			}
			if size < header || size > uint64(len(data)) {
				t.Fatalf("MP4 box %q has size %d of %d bytes left", kind, size, len(data))
			}
			body := data[header:size]
			full := func(want int) []byte { // a FullBox's payload after version and flags
				if len(body) < 4+want {
					t.Fatalf("MP4 box %q is %d bytes, too short", kind, len(body))
				}
				return body[4:]
			}
			switch kind {
			case "moov", "mdia", "minf", "stbl":
				walk(body, current)
			case "trak":
				tracks = append(tracks, track{})
				walk(body, &tracks[len(tracks)-1])
			case "tkhd":
				full(0)
				if current != nil {
					current.enabled = body[3]&1 == 1
				}
			case "hdlr":
				payload := full(8)
				if current != nil {
					current.handler = string(payload[4:8])
				}
			case "mdhd":
				if current == nil {
					break
				}
				if body[0] == 1 {
					current.duration = binary.BigEndian.Uint64(full(28)[20:])
				} else {
					current.duration = uint64(binary.BigEndian.Uint32(full(16)[12:]))
				}
			case "stsz":
				payload := full(8)
				if current != nil {
					current.samples = binary.BigEndian.Uint32(payload[4:])
				}
			}
			data = data[size:]
		}
	}
	walk(data, nil)
	return tracks
}

// The video WebKit keeps the display on for must have an audio track.
func TestPageVideoHasAnAudioTrack(t *testing.T) {
	page := servedPage(t)
	match := regexp.MustCompile(`data:video/mp4;base64,([A-Za-z0-9+/=]+)`).FindStringSubmatch(page)
	if match == nil {
		t.Fatal("page has no inline MP4 video (data:video/mp4;base64,...)")
	}
	clip, err := base64.StdEncoding.DecodeString(match[1])
	if err != nil {
		t.Fatalf("the video's data: URL is not base64: %v", err)
	}
	tracks := mp4Tracks(t, clip)
	found := map[string]bool{}
	for _, track := range tracks {
		found[track.handler] = true
		if track.handler != "vide" && track.handler != "soun" {
			continue
		}
		if !track.enabled {
			t.Errorf("the video's %q track is disabled", track.handler)
		}
		if track.samples == 0 || track.duration == 0 {
			t.Errorf("the video's %q track is empty (%d samples, duration %d)", track.handler, track.samples, track.duration)
		}
	}
	for _, handler := range []string{"vide", "soun"} {
		if !found[handler] {
			t.Errorf("the video has no %q track (tracks: %+v): WebKit keeps the display on only for a video with sound", handler, tracks)
		}
	}
}
