package stream

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CubePathInc/cubecli/internal/api"
	"github.com/CubePathInc/cubecli/internal/cmdtest"
)

func init() {
	retryBackoff = func(int) time.Duration { return time.Millisecond }
	pollEvery = time.Millisecond
}

const (
	lib = "11111111-aaaa"
	vid = "22222222-bbbb"
)

func writeFile(t *testing.T, name, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestCommandTree(t *testing.T) {
	root := NewCmd()
	if root.Name() != "stream" || len(root.Aliases) != 1 || root.Aliases[0] != "video" {
		t.Fatalf("name/aliases: %s %v", root.Name(), root.Aliases)
	}
	for _, path := range [][]string{
		{"library", "list"}, {"library", "show"}, {"library", "create"}, {"library", "update"}, {"library", "delete"},
		{"library", "domains"}, {"library", "player"}, {"library", "watermark", "set"}, {"library", "watermark", "remove"},
		{"video", "list"}, {"video", "show"}, {"video", "upload"}, {"video", "import"}, {"video", "update"},
		{"video", "delete"}, {"video", "restore"}, {"video", "reencode"}, {"video", "abort"}, {"video", "wait"},
		{"video", "embed"}, {"video", "playback"}, {"video", "subtitles", "add"}, {"video", "subtitles", "list"}, {"video", "subtitles", "delete"},
		{"video", "chapters", "set"}, {"video", "poster", "set"}, {"usage"}, {"analytics"},
	} {
		if c, _, err := root.Find(path); err != nil || c.Name() != path[len(path)-1] {
			t.Errorf("missing command %v", path)
		}
	}
}

func TestLibraryCreate(t *testing.T) {
	out, reqs, err := cmdtest.Run(t, NewCmd(), func(m, p string) (int, string) {
		return 202, `{"uuid":"` + lib + `","name":"Courses","protection":"public","resolutions":[480,720],"status":"provisioning"}`
	}, "library", "create", "Courses", "--protection", "public", "--resolutions", "480,720", "--project", "9")
	if err != nil {
		t.Fatal(err)
	}
	r := cmdtest.Last(reqs)
	if r.Method != http.MethodPost || r.Path != "/video/libraries" {
		t.Fatalf("got %s %s", r.Method, r.Path)
	}
	b := r.Obj()
	res, _ := b["resolutions"].([]interface{})
	if b["name"] != "Courses" || b["protection"] != "public" || b["project_id"] != float64(9) || len(res) != 2 {
		t.Fatalf("body %v", b)
	}
	if !strings.Contains(out, "provisioning") {
		t.Fatalf("output %q", out)
	}
}

func TestLibraryCreateValidation(t *testing.T) {
	for _, args := range [][]string{
		{"library", "create", "x", "--protection", "private"},
		{"library", "create", "x", "--resolutions", "720,999"},
		{"library", "create", "x", "--resolutions", "720,720"},
	} {
		if _, reqs, err := cmdtest.Run(t, NewCmd(), nil, args...); err == nil || len(reqs) != 0 {
			t.Fatalf("%v: %v %v", args, err, reqs)
		}
	}
}

func TestLibraryUpdate(t *testing.T) {
	if _, reqs, err := cmdtest.Run(t, NewCmd(), nil, "library", "update", lib); err == nil || len(reqs) != 0 {
		t.Fatalf("empty update: %v %v", err, reqs)
	}
	_, reqs, err := cmdtest.Run(t, NewCmd(), func(m, p string) (int, string) {
		return 200, `{"uuid":"` + lib + `","name":"New","protection":"public","resolutions":[720],"status":"active"}`
	}, "library", "update", lib, "--name", "New", "--protection", "public", "--force")
	if err != nil {
		t.Fatal(err)
	}
	r := cmdtest.Last(reqs)
	if r.Method != http.MethodPatch || r.Path != "/video/libraries/"+lib || r.Obj()["protection"] != "public" || r.Obj()["name"] != "New" {
		t.Fatalf("got %s %s %v", r.Method, r.Path, r.Obj())
	}
}

func TestLibraryDeleteForce(t *testing.T) {
	_, reqs, err := cmdtest.Run(t, NewCmd(), func(m, p string) (int, string) {
		if m == http.MethodGet {
			return 200, `{"uuid":"` + lib + `","name":"Courses","video_count":3}`
		}
		return 202, `{"uuid":"` + lib + `","status":"deleting"}`
	}, "library", "delete", lib, "-f")
	if err != nil {
		t.Fatal(err)
	}
	if r := cmdtest.Last(reqs); r.Method != http.MethodDelete || r.Path != "/video/libraries/"+lib {
		t.Fatalf("got %s %s", r.Method, r.Path)
	}
}

func TestDomains(t *testing.T) {
	respond := func(m, p string) (int, string) {
		if m == http.MethodGet {
			return 200, `{"uuid":"` + lib + `","allowed_domains":["a.com","b.com"]}`
		}
		return 200, `{"domains":["a.com","c.com"]}`
	}
	_, reqs, err := cmdtest.Run(t, NewCmd(), respond, "library", "domains", lib, "--add", "C.com", "--remove", "b.com")
	if err != nil {
		t.Fatal(err)
	}
	r := cmdtest.Last(reqs)
	if r.Method != http.MethodPut || r.Path != "/video/libraries/"+lib+"/allowed-domains" {
		t.Fatalf("got %s %s", r.Method, r.Path)
	}
	got, _ := json.Marshal(r.Obj()["domains"])
	if string(got) != `["a.com","c.com"]` {
		t.Fatalf("domains %s", got)
	}

	_, reqs, err = cmdtest.Run(t, NewCmd(), respond, "library", "domains", lib, "--clear")
	if err != nil {
		t.Fatal(err)
	}
	got, _ = json.Marshal(cmdtest.Last(reqs).Obj()["domains"])
	if string(got) != `[]` {
		t.Fatalf("clear sent %s", got)
	}

	if _, _, err := cmdtest.Run(t, NewCmd(), respond, "library", "domains", lib, "--clear", "--add", "x.com"); err == nil {
		t.Fatal("two modes accepted")
	}
}

func TestPlayerSettings(t *testing.T) {
	_, reqs, err := cmdtest.Run(t, NewCmd(), func(m, p string) (int, string) { return 200, `{"uuid":"` + lib + `"}` },
		"library", "player", lib, "--color", "#ff5500", "--rates", "0.5,1,2", "--control", "pip=false", "--compact")
	if err != nil {
		t.Fatal(err)
	}
	r := cmdtest.Last(reqs)
	if r.Method != http.MethodPatch || r.Path != "/video/libraries/"+lib+"/player" {
		t.Fatalf("got %s %s", r.Method, r.Path)
	}
	ui, _ := r.Obj()["ui"].(map[string]interface{})
	controls, _ := ui["controls"].(map[string]interface{})
	if ui["color"] != "#ff5500" || ui["compact"] != true || controls["pip"] != false {
		t.Fatalf("ui %v", ui)
	}

	_, reqs, err = cmdtest.Run(t, NewCmd(), nil, "library", "player", lib, "--reset")
	if err != nil {
		t.Fatal(err)
	}
	if body := cmdtest.Last(reqs).Obj(); body["ui"] != nil || len(body) != 1 {
		t.Fatalf("reset body %v", body)
	}
	if _, reqs, err := cmdtest.Run(t, NewCmd(), nil, "library", "player", lib, "--control", "pip"); err == nil || len(reqs) != 0 {
		t.Fatalf("bad control accepted: %v", err)
	}
}

func TestWatermark(t *testing.T) {
	img := writeFile(t, "logo.png", "PNGDATA")
	_, reqs, err := cmdtest.Run(t, NewCmd(), nil, "library", "watermark", "set", lib, img, "--position", "center", "--opacity", "50")
	if err != nil {
		t.Fatal(err)
	}
	r := cmdtest.Last(reqs)
	if r.Method != http.MethodPut || r.Path != "/video/libraries/"+lib+"/watermark" || !strings.HasPrefix(r.ContentType, "multipart/form-data") {
		t.Fatalf("got %s %s %s", r.Method, r.Path, r.ContentType)
	}
	raw := string(r.Raw)
	for _, want := range []string{`name="position"`, "center", `name="opacity"`, "50", "PNGDATA"} {
		if !strings.Contains(raw, want) {
			t.Fatalf("multipart lacks %q", want)
		}
	}
	_, reqs, err = cmdtest.Run(t, NewCmd(), nil, "library", "watermark", "set", lib, "--scale", "20")
	if err != nil {
		t.Fatal(err)
	}
	if r := cmdtest.Last(reqs); r.Method != http.MethodPatch || r.Obj()["scale_pct"] != float64(20) {
		t.Fatalf("got %s %v", r.Method, r.Obj())
	}
}

func TestVideoListQuery(t *testing.T) {
	out, reqs, err := cmdtest.Run(t, NewCmd(), func(m, p string) (int, string) {
		return 200, `{"videos":[{"uuid":"v1","title":"Talk","status":"encoding","encode_progress":40,"duration_ms":65000}],"total":1,"limit":50,"offset":0}`
	}, "video", "list", lib, "--status", "ready", "--trash", "--limit", "10")
	if err != nil {
		t.Fatal(err)
	}
	r := cmdtest.Last(reqs)
	if r.Path != "/video/libraries/"+lib+"/videos?limit=10&offset=0&status=ready&trash=true" {
		t.Fatalf("path %s", r.Path)
	}
	if !strings.Contains(out, "Talk") || !strings.Contains(out, "40%") {
		t.Fatalf("output %q", out)
	}
}

func TestImportAndWait(t *testing.T) {
	var mu sync.Mutex
	polls := 0
	out, reqs, err := cmdtest.Run(t, NewCmd(), func(m, p string) (int, string) {
		mu.Lock()
		defer mu.Unlock()
		if m == http.MethodPost {
			return 202, `{"uuid":"` + vid + `","status":"fetching","title":"in"}`
		}
		polls++
		if polls < 3 {
			return 200, `{"uuid":"` + vid + `","status":"encoding","encode_progress":50}`
		}
		return 200, `{"uuid":"` + vid + `","status":"ready","title":"in","embed_url":"https://p/embed"}`
	}, "video", "import", lib, "--url", "https://x.test/in.mp4", "--title", "in", "--wait")
	if err != nil {
		t.Fatal(err)
	}
	first := reqs[0]
	if first.Path != "/video/libraries/"+lib+"/videos/fetch" || first.Obj()["url"] != "https://x.test/in.mp4" || first.Obj()["title"] != "in" {
		t.Fatalf("first request %s %v", first.Path, first.Obj())
	}
	if !strings.Contains(out, "Video is ready") {
		t.Fatalf("output %q", out)
	}
}

func TestWaitFailedIsAnError(t *testing.T) {
	_, _, err := cmdtest.Run(t, NewCmd(), func(m, p string) (int, string) {
		return 200, `{"uuid":"` + vid + `","status":"failed","error":"unsupported_media"}`
	}, "video", "wait", lib, vid)
	if err == nil || !strings.Contains(err.Error(), "unsupported_media") {
		t.Fatalf("err %v", err)
	}
}

func TestWaitFailedPrintsErrorMessage(t *testing.T) {
	_, _, err := cmdtest.Run(t, NewCmd(), func(m, p string) (int, string) {
		return 200, `{"uuid":"` + vid + `","status":"failed","error":"source_frame_rate_too_high","error_message":"The frame rate is too high for the size of the video."}`
	}, "video", "wait", lib, vid)
	if err == nil || !strings.Contains(err.Error(), "source_frame_rate_too_high") || !strings.Contains(err.Error(), "frame rate is too high") {
		t.Fatalf("err %v", err)
	}
}

func TestWaitTimeout(t *testing.T) {
	_, _, err := cmdtest.Run(t, NewCmd(), func(m, p string) (int, string) {
		return 200, `{"uuid":"` + vid + `","status":"encoding"}`
	}, "video", "wait", lib, vid, "--timeout", "30ms")
	if err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("err %v", err)
	}
}

func TestVideoUpdateDeleteRestore(t *testing.T) {
	_, reqs, err := cmdtest.Run(t, NewCmd(), nil, "video", "update", lib, vid, "--title", "T", "--description", "")
	if err != nil {
		t.Fatal(err)
	}
	b := cmdtest.Last(reqs).Obj()
	if desc, present := b["description"]; !present || desc != nil || b["title"] != "T" {
		t.Fatalf("body %v", b)
	}
	if _, reqs, err := cmdtest.Run(t, NewCmd(), nil, "video", "update", lib, vid); err == nil || len(reqs) != 0 {
		t.Fatal("empty update accepted")
	}
	_, reqs, err = cmdtest.Run(t, NewCmd(), func(m, p string) (int, string) { return 202, `{"uuid":"` + vid + `","title":"T","status":"ready"}` }, "video", "delete", lib, vid, "-f")
	if err != nil {
		t.Fatal(err)
	}
	if r := cmdtest.Last(reqs); r.Method != http.MethodDelete || r.Path != "/video/libraries/"+lib+"/videos/"+vid {
		t.Fatalf("delete %s %s", r.Method, r.Path)
	}
	_, reqs, err = cmdtest.Run(t, NewCmd(), nil, "video", "restore", lib, vid)
	if err != nil {
		t.Fatal(err)
	}
	if r := cmdtest.Last(reqs); r.Method != http.MethodPost || !strings.HasSuffix(r.Path, "/restore") {
		t.Fatalf("restore %s %s", r.Method, r.Path)
	}
}

// storage is a fake S3: it stores the parts and can fail the first PUT of a part.
type storage struct {
	mu       sync.Mutex
	parts    map[string]string
	failOnce map[string]bool
	puts     int
}

func newStorage(failFirst ...string) (*storage, *httptest.Server) {
	s := &storage{parts: map[string]string{}, failOnce: map[string]bool{}}
	for _, p := range failFirst {
		s.failOnce[p] = true
	}
	return s, httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.puts++
		if r.Header.Get("Authorization") != "" {
			http.Error(w, "credentials leaked to storage", 400)
			return
		}
		n := r.URL.Query().Get("n")
		if s.failOnce[n] {
			delete(s.failOnce, n)
			http.Error(w, "boom", 500)
			return
		}
		buf := make([]byte, r.ContentLength)
		_, _ = r.Body.Read(buf)
		for read := 0; read < len(buf); {
			k, err := r.Body.Read(buf[read:])
			read += k
			if err != nil {
				break
			}
		}
		s.parts[n] = string(buf)
		w.Header().Set("ETag", `"etag`+n+`"`)
	}))
}

func uploadResponder(storageURL string, partSize, partCount int, completeStatus string) cmdtest.RequestResponder {
	return func(r cmdtest.Request) (int, string) {
		switch {
		case r.Method == http.MethodPost && strings.HasSuffix(r.Path, "/videos"):
			return 201, fmt.Sprintf(`{"uuid":"%s","status":"created","upload":{"upload_id":"u","part_size":%d,"part_count":%d}}`, vid, partSize, partCount)
		case strings.HasSuffix(r.Path, "/upload/parts"):
			nums, _ := r.Obj()["part_numbers"].([]interface{})
			var parts []string
			for _, n := range nums {
				parts = append(parts, fmt.Sprintf(`{"part_number":%d,"url":"%s/part?n=%d&X-Amz-Signature=secret"}`, int(n.(float64)), storageURL, int(n.(float64))))
			}
			return 200, `{"parts":[` + strings.Join(parts, ",") + `]}`
		case strings.HasSuffix(r.Path, "/upload/complete"):
			return 200, fmt.Sprintf(`{"uuid":"%s","status":"%s"}`, vid, completeStatus)
		case strings.HasSuffix(r.Path, "/upload/abort"):
			return 204, `{}`
		}
		return 200, `{"uuid":"` + vid + `","status":"ready"}`
	}
}

func TestUploadParts(t *testing.T) {
	st, srv := newStorage("2") // part 2 fails once and is retried with a fresh URL
	defer srv.Close()
	file := writeFile(t, "talk.mp4", "0123456789") // 10 bytes: parts of 4, 4, 2
	_, reqs, err := cmdtest.RunR(t, NewCmd(), uploadResponder(srv.URL, 4, 3, "uploaded"), "video", "upload", lib, file, "--parallel", "2")
	if err != nil {
		t.Fatal(err)
	}
	if st.parts["1"] != "0123" || st.parts["2"] != "4567" || st.parts["3"] != "89" {
		t.Fatalf("stored %v", st.parts)
	}
	if st.puts != 4 {
		t.Fatalf("expected 4 PUTs (one retried), got %d", st.puts)
	}
	create := reqs[0]
	if create.Obj()["title"] != "talk" || create.Obj()["size"] != float64(10) || create.Obj()["content_type"] != "video/mp4" {
		t.Fatalf("create body %v", create.Obj())
	}
	complete := cmdtest.Last(reqs)
	if !strings.HasSuffix(complete.Path, "/upload/complete") {
		t.Fatalf("last request %s", complete.Path)
	}
	parts, _ := complete.Obj()["parts"].([]interface{})
	if len(parts) != 3 {
		t.Fatalf("parts %v", parts)
	}
	p2, _ := parts[1].(map[string]interface{})
	if p2["n"] != float64(2) || p2["etag"] != `"etag2"` {
		t.Fatalf("part 2 %v", p2)
	}
}

func TestUploadAbortsWhenAPartKeepsFailing(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Error(w, "no", 500) }))
	defer srv.Close()
	file := writeFile(t, "talk.mp4", "0123456789")
	_, reqs, err := cmdtest.RunR(t, NewCmd(), uploadResponder(srv.URL, 4, 3, "uploaded"), "video", "upload", lib, file)
	if err == nil || !strings.Contains(err.Error(), "failed after 4 attempts") {
		t.Fatalf("err %v", err)
	}
	if strings.Contains(err.Error(), "X-Amz-Signature") || strings.Contains(err.Error(), srv.URL) {
		t.Fatalf("error leaks the presigned URL: %v", err)
	}
	if last := cmdtest.Last(reqs); !strings.HasSuffix(last.Path, "/upload/abort") {
		t.Fatalf("the upload was not aborted; last request %s", last.Path)
	}
}

func TestUploadChecksTheFileBeforeCallingTheAPI(t *testing.T) {
	empty := writeFile(t, "empty.mp4", "")
	for _, args := range [][]string{
		{"video", "upload", lib, empty},
		{"video", "upload", lib, filepath.Join(t.TempDir(), "missing.mp4")},
		{"video", "upload", lib, t.TempDir()},
		{"video", "upload", lib, empty, "--parallel", "99"},
	} {
		if _, reqs, err := cmdtest.Run(t, NewCmd(), nil, args...); err == nil || len(reqs) != 0 {
			t.Fatalf("%v: err %v, %d requests", args, err, len(reqs))
		}
	}
}

func TestUploadWait(t *testing.T) {
	_, srv := newStorage()
	defer srv.Close()
	file := writeFile(t, "a.mov", "xy")
	out, _, err := cmdtest.RunR(t, NewCmd(), uploadResponder(srv.URL, 8, 1, "uploaded"), "video", "upload", lib, file, "--title", "Mine", "--wait")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "Video is ready") {
		t.Fatalf("output %q", out)
	}
}

func TestEmbedIframeAndComponent(t *testing.T) {
	respond := func(protection string) cmdtest.Responder {
		return func(m, p string) (int, string) {
			if strings.Contains(p, "/videos/") {
				return 200, `{"uuid":"` + vid + `","status":"ready","attempt":2,"embed_url":"https://player.cubepath.stream/embed/` + lib + `/` + vid + `","poster_url":"https://v-1.cubecdn.io/p.jpg"}`
			}
			return 200, `{"uuid":"` + lib + `","protection":"` + protection + `","delivery_host":"v-1.cubecdn.io","allowed_domains":["example.com"]}`
		}
	}
	out, _, err := cmdtest.Run(t, NewCmd(), respond("signed"), "video", "embed", lib, vid, "--width", "800", "--height", "450")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, `<iframe src="https://player.cubepath.stream/embed/`+lib+`/`+vid+`" width="800" height="450"`) || !strings.Contains(out, "example.com") {
		t.Fatalf("iframe output %q", out)
	}
	out, reqs, err := cmdtest.Run(t, NewCmd(), playbackResponder("signed"), "video", "embed", lib, vid, "--component")
	if err != nil {
		t.Fatal(err)
	}
	if r := cmdtest.Last(reqs); r.Path != "/video/libraries/"+lib+"/videos/"+vid+"/playback" || r.Method != http.MethodGet {
		t.Fatalf("request %s %s", r.Method, r.Path)
	}
	if !strings.Contains(out, `src="https://player.cubepath.stream/hls/`+vid+`/master.m3u8?pt=1.abc"`) || !strings.Contains(out, "<cubepath-player") {
		t.Fatalf("signed component output %q", out)
	}
	out, _, err = cmdtest.Run(t, NewCmd(), playbackResponder("public"), "video", "embed", lib, vid, "--component")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, `src="https://v-1.cubecdn.io/`+vid+`/2/master.m3u8"`) || strings.Contains(out, "pt=") {
		t.Fatalf("public component output %q", out)
	}
}

func playbackResponder(protection string) cmdtest.Responder {
	return func(m, p string) (int, string) {
		switch {
		case strings.Contains(p, "/playback"):
			if protection == "signed" {
				return 200, `{"video":"` + vid + `","library":"` + lib + `","protection":"signed","src":"https://player.cubepath.stream/hls/` + vid + `/master.m3u8?pt=1.abc","storyboard":"https://player.cubepath.stream/hls/` + vid + `/storyboard.vtt?pt=1.abc","poster":"https://v-1.cubecdn.io/p.jpg?token=v2.x&expires=9","token":"1.abc","expires_at":"2027-01-15T14:00:00Z","allowed_domains":[],"meta":{"v":1,"title":"A \"quoted\" <b>&</b> title"}}`
			}
			return 200, `{"video":"` + vid + `","library":"` + lib + `","protection":"public","src":"https://v-1.cubecdn.io/` + vid + `/2/master.m3u8","storyboard":null,"poster":null,"token":null,"expires_at":null,"allowed_domains":[],"meta":{"v":1}}`
		case strings.Contains(p, "/videos/"):
			return 200, `{"uuid":"` + vid + `","status":"ready","attempt":2,"embed_url":"https://player.cubepath.stream/embed/` + lib + `/` + vid + `"}`
		}
		return 200, `{"uuid":"` + lib + `","protection":"` + protection + `","allowed_domains":[]}`
	}
}

func TestPlayback(t *testing.T) {
	for _, bad := range []string{"299", "21601", "0", "-5"} {
		if _, _, err := cmdtest.Run(t, NewCmd(), playbackResponder("signed"), "video", "playback", lib, vid, "--expires-in", bad); err == nil {
			t.Errorf("--expires-in %s accepted", bad)
		}
	}
	out, reqs, err := cmdtest.Run(t, NewCmd(), playbackResponder("signed"), "video", "playback", lib, vid, "--expires-in", "3600", "--html")
	if err != nil {
		t.Fatal(err)
	}
	if r := cmdtest.Last(reqs); !strings.HasSuffix(r.Path, "/playback?expires_in=3600") {
		t.Fatalf("request %+v", r)
	}
	for _, want := range []string{
		`meta="{&#34;v&#34;:1,&#34;title&#34;:&#34;A \&#34;quoted\&#34; &lt;b&gt;&amp;&lt;/b&gt; title&#34;}"`,
		`poster="https://v-1.cubecdn.io/p.jpg?token=v2.x&amp;expires=9"`,
		`storyboard="https://player.cubepath.stream/hls/` + vid + `/storyboard.vtt?pt=1.abc"`,
		"2027-01-15T14:00:00Z",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in %q", want, out)
		}
	}
	out, _, err = cmdtest.Run(t, NewCmd(), playbackResponder("public"), "video", "playback", lib, vid)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "https://v-1.cubecdn.io/"+vid+"/2/master.m3u8") || strings.Contains(out, "expires at") {
		t.Fatalf("public output %q", out)
	}
	for _, code := range []int{409, 410} {
		c := code
		if _, _, err := cmdtest.Run(t, NewCmd(), func(m, p string) (int, string) { return c, `{"detail":"nope","code":"x"}` }, "video", "playback", lib, vid); err == nil {
			t.Errorf("%d not reported", c)
		}
	}
}

func TestSubtitles(t *testing.T) {
	srt := writeFile(t, "talk.srt", "1\n00:00:01,000 --> 00:00:02,000\nHola\n")
	_, reqs, err := cmdtest.Run(t, NewCmd(), func(m, p string) (int, string) { return 201, `{"lang":"es","cues":1}` },
		"video", "subtitles", "add", lib, vid, "es", srt, "--label", "Español", "--default")
	if err != nil {
		t.Fatal(err)
	}
	r := cmdtest.Last(reqs)
	if r.Method != http.MethodPut || r.Path != "/video/libraries/"+lib+"/videos/"+vid+"/subtitles/es" {
		t.Fatalf("got %s %s", r.Method, r.Path)
	}
	raw := string(r.Raw)
	for _, want := range []string{`name="label"`, "Español", `name="default"`, "true", "Hola"} {
		if !strings.Contains(raw, want) {
			t.Fatalf("multipart lacks %q", want)
		}
	}
	big := writeFile(t, "big.vtt", strings.Repeat("x", 1*mib+1))
	if _, reqs, err := cmdtest.Run(t, NewCmd(), nil, "video", "subtitles", "add", lib, vid, "es", big); err == nil || len(reqs) != 0 {
		t.Fatalf("oversized subtitle sent: %v", err)
	}
	_, reqs, err = cmdtest.Run(t, NewCmd(), nil, "video", "subtitles", "delete", lib, vid, "es", "-f")
	if err != nil {
		t.Fatal(err)
	}
	if r := cmdtest.Last(reqs); r.Method != http.MethodDelete || !strings.HasSuffix(r.Path, "/subtitles/es") {
		t.Fatalf("delete %s %s", r.Method, r.Path)
	}
}

func TestChapters(t *testing.T) {
	txt := writeFile(t, "ch.txt", "0:00 Intro\n1:30 First topic\n1:02:15 Questions\n")
	_, reqs, err := cmdtest.Run(t, NewCmd(), func(m, p string) (int, string) { return 200, `{"chapters":[]}` },
		"video", "chapters", "set", lib, vid, "--file", txt)
	if err != nil {
		t.Fatal(err)
	}
	r := cmdtest.Last(reqs)
	if r.Method != http.MethodPut || !strings.HasSuffix(r.Path, "/chapters") {
		t.Fatalf("got %s %s", r.Method, r.Path)
	}
	ch, _ := r.Obj()["chapters"].([]interface{})
	last, _ := ch[2].(map[string]interface{})
	if len(ch) != 3 || last["start_seconds"] != float64(3735) || last["title"] != "Questions" {
		t.Fatalf("chapters %v", ch)
	}

	got, err := parseChapters([]byte(`{"chapters":[{"start_seconds":5,"title":"A"}]}`))
	if err != nil || len(got) != 1 || got[0].StartSeconds != 5 {
		t.Fatalf("json object: %v %v", got, err)
	}
	if got, err = parseChapters([]byte(`[{"start_seconds":0,"title":"A"}]`)); err != nil || len(got) != 1 {
		t.Fatalf("json list: %v %v", got, err)
	}
	if _, err = parseChapters([]byte("Intro without a time")); err == nil {
		t.Fatal("bad line accepted")
	}
	if _, _, err := cmdtest.Run(t, NewCmd(), nil, "video", "chapters", "set", lib, vid); err == nil {
		t.Fatal("set without file or clear accepted")
	}
	_, reqs, err = cmdtest.Run(t, NewCmd(), nil, "video", "chapters", "set", lib, vid, "--clear", "-f")
	if err != nil {
		t.Fatal(err)
	}
	if body := string(cmdtest.Last(reqs).Raw); !strings.Contains(body, `"chapters":[]`) {
		t.Fatalf("clear body %s", body)
	}
}

func TestPoster(t *testing.T) {
	_, reqs, err := cmdtest.Run(t, NewCmd(), nil, "video", "poster", "set", lib, vid, "--frame", "3")
	if err != nil {
		t.Fatal(err)
	}
	if r := cmdtest.Last(reqs); r.Method != http.MethodPut || r.Obj()["frame"] != float64(3) {
		t.Fatalf("frame: %s %v", r.Method, r.Obj())
	}
	img := writeFile(t, "c.jpg", "JPG")
	_, reqs, err = cmdtest.Run(t, NewCmd(), nil, "video", "poster", "set", lib, vid, img)
	if err != nil {
		t.Fatal(err)
	}
	if r := cmdtest.Last(reqs); !strings.HasPrefix(r.ContentType, "multipart/form-data") {
		t.Fatalf("upload content type %s", r.ContentType)
	}
	for _, args := range [][]string{
		{"video", "poster", "set", lib, vid},
		{"video", "poster", "set", lib, vid, img, "--frame", "2"},
		{"video", "poster", "set", lib, vid, "--frame", "9"},
	} {
		if _, reqs, err := cmdtest.Run(t, NewCmd(), nil, args...); err == nil || len(reqs) != 0 {
			t.Fatalf("%v accepted", args)
		}
	}
}

func TestUsageAndAnalytics(t *testing.T) {
	out, reqs, err := cmdtest.Run(t, NewCmd(), func(m, p string) (int, string) {
		return 200, `{"months":[{"month":"2026-12","libraries":[{"library_uuid":"l","name":"Courses","encoding":{"videos":2,"source_seconds":600},"delivery":{"bytes":1073741824,"requests":10},"storage_bytes":2048,"videos_total":2,"views":7}]}]}`
	}, "usage", "--from", "2026-11", "--to", "2026-12")
	if err != nil {
		t.Fatal(err)
	}
	if cmdtest.Last(reqs).Path != "/video/usage?from=2026-11&to=2026-12" || !strings.Contains(out, "Courses") || !strings.Contains(out, "1.00 GiB") {
		t.Fatalf("usage %s %q", cmdtest.Last(reqs).Path, out)
	}
	if _, reqs, err := cmdtest.Run(t, NewCmd(), nil, "usage", "--from", "december"); err == nil || len(reqs) != 0 {
		t.Fatal("bad month accepted")
	}

	out, reqs, err = cmdtest.Run(t, NewCmd(), func(m, p string) (int, string) {
		return 200, `{"since":"a","until":"b","summary":{"loads":5,"views":3,"viewers":2,"watch_seconds":90.5,"avg_view_seconds":30,"startup_p50_ms":400,"startup_p95_ms":900,"rebuffer_ratio":0.01,"error_sessions":0},"top_videos":[{"uuid":"v","title":"Talk","views":3,"watch_seconds":90}],"countries":[{"key":"ES","views":3,"watch_seconds":90}],"embed_hosts":[],"devices":[]}`
	}, "analytics", lib, "--since", "2026-12-01", "--until", "2026-12-08T00:00:00Z")
	if err != nil {
		t.Fatal(err)
	}
	r := cmdtest.Last(reqs)
	if r.Path != "/video/libraries/"+lib+"/analytics?since=2026-12-01&until=2026-12-08T00%3A00%3A00Z" || !strings.Contains(out, "Talk") || !strings.Contains(out, "ES") {
		t.Fatalf("analytics %s %q", r.Path, out)
	}
	_, reqs, err = cmdtest.Run(t, NewCmd(), func(m, p string) (int, string) {
		return 200, `{"summary":{},"qualities":[],"errors":[]}`
	}, "analytics", lib, vid, "--since", "24h")
	if err != nil {
		t.Fatal(err)
	}
	if p := cmdtest.Last(reqs).Path; !strings.HasPrefix(p, "/video/libraries/"+lib+"/videos/"+vid+"/analytics?since=") {
		t.Fatalf("video analytics path %s", p)
	}
	if _, reqs, err := cmdtest.Run(t, NewCmd(), nil, "analytics", lib, "--since", "yesterday"); err == nil || len(reqs) != 0 {
		t.Fatal("bad window accepted")
	}
}

func TestParseWindow(t *testing.T) {
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	for in, want := range map[string]string{"24h": "2026-12-23T12:00:00Z", "7d": "2026-12-17T12:00:00Z", "2026-12-01": "2026-12-01"} {
		if got, err := parseWindow(in, now); err != nil || got != want {
			t.Errorf("%s: %q %v", in, got, err)
		}
	}
}

func TestJSONOutputIsPassedThrough(t *testing.T) {
	out, _, err := cmdtest.Run(t, NewCmd(), func(m, p string) (int, string) { return 200, `[{"uuid":"l1","name":"A"}]` }, "library", "list", "--json")
	if err != nil {
		t.Fatal(err)
	}
	var v []map[string]interface{}
	if err := json.Unmarshal([]byte(out), &v); err != nil || v[0]["uuid"] != "l1" {
		t.Fatalf("not clean JSON: %q %v", out, err)
	}
}

func TestRestoreRepeatsWhileTheFilesAreStillMoving(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls < 3 {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"detail":"still moving"}`))
			return
		}
		_, _ = w.Write([]byte(`{"uuid":"v","status":"ready"}`))
	}))
	defer srv.Close()
	resp, err := restoreVideo(api.NewClient(srv.URL, "t"), "/video/libraries/l/videos/v/restore", 0)
	if err != nil || calls != 3 || !strings.Contains(string(resp), "ready") {
		t.Fatalf("calls=%d err=%v resp=%s", calls, err, resp)
	}
}

func TestRestoreDoesNotRepeatOtherErrors(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		http.Error(w, `{"detail":"gone"}`, http.StatusGone)
	}))
	defer srv.Close()
	if _, err := restoreVideo(api.NewClient(srv.URL, "t"), "/x/restore", 0); err == nil || calls != 1 {
		t.Fatalf("calls=%d err=%v", calls, err)
	}
}

func TestLibraryUpdateDRM(t *testing.T) {
	resp := func(m, p string) (int, string) {
		return 200, `{"uuid":"` + lib + `","name":"New","protection":"signed","status":"active","drm":{"enabled":true,"systems":["widevine"]}}`
	}
	out, reqs, err := cmdtest.Run(t, NewCmd(), resp, "library", "update", lib, "--drm", "--drm-systems", "Widevine,playready")
	if err != nil {
		t.Fatal(err)
	}
	drm, _ := cmdtest.Last(reqs).Obj()["drm"].(map[string]interface{})
	if drm["enabled"] != true || len(drm["systems"].([]interface{})) != 2 || drm["systems"].([]interface{})[0] != "widevine" {
		t.Fatalf("drm body: %v", cmdtest.Last(reqs).Obj())
	}
	if !strings.Contains(out, "widevine") {
		t.Fatalf("output: %s", out)
	}
	_, reqs, err = cmdtest.Run(t, NewCmd(), resp, "library", "update", lib, "--no-drm")
	if err != nil {
		t.Fatal(err)
	}
	if v, ok := cmdtest.Last(reqs).Obj()["drm"]; !ok || v != nil {
		t.Fatalf("no-drm must send drm:null, got %v", cmdtest.Last(reqs).Obj())
	}
	for _, args := range [][]string{
		{"--drm", "--no-drm"}, {"--drm-systems", "widevine"}, {"--no-drm", "--drm-systems", "widevine"},
		{"--drm", "--drm-systems", "clearkey"}, {"--drm", "--drm-systems", "widevine,widevine"},
	} {
		if _, reqs, err := cmdtest.Run(t, NewCmd(), nil, append([]string{"library", "update", lib}, args...)...); err == nil || len(reqs) != 0 {
			t.Errorf("%v must fail without a request: %v", args, err)
		}
	}
}
