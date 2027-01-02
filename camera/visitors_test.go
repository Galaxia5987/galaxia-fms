package camera

import (
	"context"
	"encoding/json"
	"github.com/DavidMasin/galaxia-fms/blur"
	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/assert"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// displayFms has an audience display, and remembers whatever it was asked for.
type displayFms struct {
	*httptest.Server
	mutex sync.Mutex
	asked []string
	say   chan string
}

func newDisplayFms(t *testing.T) *displayFms {
	fms := &displayFms{say: make(chan string, 10)}
	fms.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fms.mutex.Lock()
		fms.asked = append(fms.asked, r.URL.RequestURI())
		fms.mutex.Unlock()
		assert.Empty(t, r.Header.Get("Authorization"), "nothing that needs a login may come this way")
		if r.URL.Path != audiencePath+"/websocket" {
			_, _ = w.Write([]byte("file " + r.URL.Path))
			return
		}
		connection, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer connection.Close()
		for _, text := range []string{`{"type":"displayConfiguration","data":"/displays/logo"}`, `{"type":"game","data":1}`,
			`{"type":"matchTime","data":1}`, `{"type":"matchTime","data":2}`, `{"type":"playSound","data":"old"}`} {
			_ = connection.WriteMessage(websocket.TextMessage, []byte(text))
		}
		for text := range fms.say {
			if connection.WriteMessage(websocket.TextMessage, []byte(text)) != nil {
				return
			}
		}
	}))
	t.Cleanup(fms.Close)
	return fms
}

func (fms *displayFms) paths() []string {
	fms.mutex.Lock()
	defer fms.mutex.Unlock()
	return append([]string{}, fms.asked...)
}

func visitorsForTest(t *testing.T, fms string) *Visitors {
	receiver, err := NewReceiver(t.TempDir())
	assert.Nil(t, err)
	receiver.Recorder, err = NewRecorder(t.TempDir(), 1<<30)
	assert.Nil(t, err)
	for _, name := range []string{"gate", "side"} {
		receiver.feeds[name] = &feed{Name: name, Live: true, LastSeen: time.Now(), video: newVideoStream(), picture: []byte("picture of " + name)}
	}
	visitors, err := NewVisitors(receiver, filepath.Join(t.TempDir(), "visitors.json"), "127.0.0.1", 0, fms)
	assert.Nil(t, err)
	receiver.Visitors = visitors
	return visitors
}

func on(t *testing.T, visitors *Visitors, asked visitorChange) {
	yes := true
	asked.On = &yes
	assert.Nil(t, visitors.change(asked))
}

func visit(visitors *Visitors, method, target, pass string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, target, nil)
	r.RemoteAddr, r.Host = "172.20.3.78:5000", "192.168.1.20:8800"
	if pass != "" {
		r.AddCookie(&http.Cookie{Name: visitorCookie, Value: pass})
	}
	recorder := httptest.NewRecorder()
	visitors.ServeHTTP(recorder, r)
	return recorder
}

func TestVisitorsNeedTheCode(t *testing.T) {
	visitors := visitorsForTest(t, "")
	assert.Len(t, visitors.chosen().Code, visitorCodeDigits)
	pass := func() string { settings := visitors.chosen(); return settings.pass() }
	assert.Equal(t, http.StatusUnauthorized, visit(visitors, "GET", "/now.json", pass()).Code, "off until it is turned on")
	assert.Equal(t, http.StatusNotFound, visit(visitors, "GET", "/enter?code="+visitors.chosen().Code, "").Code)

	shown, yes := []string{"gate"}, true
	on(t, visitors, visitorChange{Shown: &shown, Cameras: &yes})
	for _, path := range []string{"/now.json", "/picture/gate", "/live/gate", "/displays/audience", "/static/js/a.js", "/api/v1/time"} {
		assert.Equal(t, http.StatusUnauthorized, visit(visitors, "GET", path, "").Code, path)
		assert.Equal(t, http.StatusUnauthorized, visit(visitors, "GET", path, "guess").Code, path)
	}
	assert.Contains(t, visit(visitors, "GET", "/", "").Body.String(), "Give the code")
	assert.Equal(t, "/?wrong=1", visit(visitors, "GET", "/enter?code=1", "").Header().Get("Location"))

	code := visitors.chosen().Code
	entered := visit(visitors, "GET", "/enter?code="+code[:4]+"+"+code[4:], "")
	assert.Equal(t, "/", entered.Header().Get("Location"))
	given := entered.Result().Cookies()[0]
	assert.True(t, given.HttpOnly)
	assert.Equal(t, http.StatusOK, visit(visitors, "GET", "/picture/gate", given.Value).Code)

	// Kept over a restart, and gone with another code.
	again, err := NewVisitors(visitors.receiver, visitors.path, "", 0, "")
	assert.Nil(t, err)
	assert.Equal(t, http.StatusOK, visit(again, "GET", "/picture/gate", given.Value).Code)
	assert.Nil(t, visitors.change(visitorChange{NewCode: true}))
	assert.Equal(t, http.StatusUnauthorized, visit(visitors, "GET", "/picture/gate", given.Value).Code)
	assert.Nil(t, visitors.change(visitorChange{Anyone: &yes}))
	assert.Equal(t, http.StatusOK, visit(visitors, "GET", "/picture/gate", "").Code)
}

func TestVisitorsCannotGuessForLong(t *testing.T) {
	visitors := visitorsForTest(t, "")
	now := time.Now()
	visitors.now = func() time.Time { return now }
	on(t, visitors, visitorChange{})
	for range triesEach {
		assert.Equal(t, "/?wrong=1", visit(visitors, "GET", "/enter?code=x", "").Header().Get("Location"))
	}
	assert.Equal(t, "/?wait=1", visit(visitors, "GET", "/enter?code="+visitors.chosen().Code, "").Header().Get("Location"))
	now = now.Add(triesWindow + time.Second)
	assert.Equal(t, "/", visit(visitors, "GET", "/enter?code="+visitors.chosen().Code, "").Header().Get("Location"))
}

func TestVisitorsSeeOnlyWhatIsShown(t *testing.T) {
	visitors := visitorsForTest(t, "")
	yes, no := true, false
	shown := []string{"gate"}
	on(t, visitors, visitorChange{Anyone: &yes, Shown: &shown})
	code := func(path string) int { return visit(visitors, "GET", path, "").Code }
	assert.Equal(t, http.StatusNotFound, code("/picture/gate"), "the cameras are off at first")
	assert.Nil(t, visitors.change(visitorChange{Cameras: &yes}))
	assert.Equal(t, http.StatusOK, code("/picture/gate"))
	assert.Equal(t, http.StatusNotFound, code("/picture/side"), "nobody ticked it")
	assert.Equal(t, http.StatusNotFound, code("/live/side"))
	assert.NotContains(t, visit(visitors, "GET", "/now.json", "").Body.String(), "side")

	_, err := visitors.receiver.Recorder.chooseBlur("gate", blur.Settings{Areas: []blur.Area{{X: .1, Y: .1, Width: .2, Height: .2}}})
	assert.Nil(t, err)
	assert.Equal(t, http.StatusNotFound, code("/picture/gate"), "it has a place that nobody may see")
	assert.Nil(t, os.WriteFile(filepath.Join(visitors.receiver.Recorder.folder, blurFile), []byte("{"), 0o644))
	assert.Nil(t, visitors.change(visitorChange{Cameras: &no}))
	assert.Equal(t, http.StatusNotFound, code("/picture/gate"))
}

// Whatever else the camera program and the FMS answer must not be there, also for somebody with the code.
func TestVisitorsReachNothingElse(t *testing.T) {
	fms := newDisplayFms(t)
	visitors := visitorsForTest(t, fms.URL)
	yes, shown := true, []string{"gate", "side"}
	on(t, visitors, visitorChange{Anyone: &yes, Cameras: &yes, Shown: &shown})
	for _, path := range []string{
		"/recordings.json", "/recordings/a/gate.mp4", "/history.json", "/history/gate/1.jpg", "/status.json", "/cameras.json",
		"/fms.json", "/fms/events", "/doglog", "/blur", "/blur.json", "/field3d", "/follow/status.json", "/aim.json", "/phone.json",
		"/visitors", "/visitors.json", "/load.json", "/video/gate", "/static/page.js",
		"/match_play", "/match_play/websocket", "/setup/settings", "/login", "/display", "/displays/field_monitor",
		"/displays/workshop", "/displays/audience/", "/api/arena/websocket", "/api/v1/match", "/api/v1/match/start", "/api/v1/events",
		"/api/teams/5987", "/api/teams/5987/avatar/x", "/api/matches/test", "/static/logs/20270102.csv", "/static/js/../logs/a.json",
		"/static/js/%2e%2e/logs/a.json", "/static/js/..%2flogs/a.json", "/static/css", "/static/", "/static/js/", "//static/js/a.js",
		"/page/", "/page/page.js", "/page/../static/page.js", "/page/settings.html",
	} {
		if code := visit(visitors, "GET", path, "").Code; path == "/static/page.js" {
			assert.NotEqual(t, http.StatusOK, code, path)
		} else {
			assert.Equal(t, http.StatusNotFound, code, path)
		}
	}
	for _, method := range []string{"POST", "PUT", "DELETE", "PATCH", "OPTIONS", "CONNECT"} {
		for _, path := range []string{"/api/visitors", "/api/cameras/gate", "/displays/audience", "/match_play", "/picture"} {
			assert.Equal(t, http.StatusMethodNotAllowed, visit(visitors, method, path, "").Code, method+path)
		}
	}
	assert.Empty(t, fms.paths(), "the FMS hears of none of it")
}

func TestVisitorsAreFromPrivateNetworksAndByAddress(t *testing.T) {
	visitors := visitorsForTest(t, "")
	yes := true
	on(t, visitors, visitorChange{Anyone: &yes})
	look := func(from, host string) int {
		r := httptest.NewRequest("GET", "/now.json", nil)
		r.RemoteAddr, r.Host = from, host
		recorder := httptest.NewRecorder()
		visitors.ServeHTTP(recorder, r)
		return recorder.Code
	}
	assert.Equal(t, http.StatusOK, look("172.20.3.78:1", "192.168.1.20:8800"))
	assert.Equal(t, http.StatusForbidden, look("8.8.8.8:1", "192.168.1.20:8800"))
	assert.Equal(t, http.StatusForbidden, look("172.20.3.78:1", "evil.example:8800"))
}

func TestVisitorSettingsAreForThisComputer(t *testing.T) {
	visitors := visitorsForTest(t, "")
	receiver := visitors.receiver
	receiver.Viewers, _ = ParseViewers("10.0.100.5")
	assert.Equal(t, http.StatusOK, request(receiver, "GET", "/visitors", "127.0.0.1", "localhost:8791", nil).Code)
	for _, path := range []string{"/visitors", "/visitors.json"} {
		assert.Equal(t, http.StatusForbidden, request(receiver, "GET", path, "10.0.100.5", "10.0.100.20:8791", nil).Code, path)
	}
	post := func(from, kind, body string) int {
		r := httptest.NewRequest("POST", "/api/visitors", strings.NewReader(body))
		r.RemoteAddr, r.Host = from+":5000", "localhost:8791"
		r.Header.Set("Content-Type", kind)
		recorder := httptest.NewRecorder()
		receiver.ServeHTTP(recorder, r)
		return recorder.Code
	}
	assert.Equal(t, http.StatusForbidden, post("10.0.100.5", "application/json", `{"on":true}`))
	assert.Equal(t, http.StatusUnsupportedMediaType, post("127.0.0.1", "text/plain", `{"on":true}`), "another site's page")
	assert.False(t, visitors.chosen().On)
	assert.Equal(t, http.StatusConflict, post("127.0.0.1", "application/json", `{"address":"8.8.8.8"}`))
	assert.Equal(t, http.StatusOK, post("127.0.0.1", "application/json", `{"on":true,"address":"192.168.1.20"}`))
	assert.True(t, visitors.chosen().On)

	// The router leads to this computer's address on the field's network, which it does not have in FMS mode.
	receiver.ownField = func() []net.IP { return []net.IP{net.IPv4(10, 0, 100, 20)} }
	assert.Empty(t, visitors.tell().Problem)
	receiver.ownField = func() []net.IP { return nil }
	assert.Contains(t, visitors.tell().Problem, "In FMS mode")
	assert.Equal(t, http.StatusOK, post("127.0.0.1", "application/json", `{"address":""}`))
	assert.Empty(t, visitors.tell().Problem, "nobody comes through a router")
}

// The whole of it over the network: the FMS's display passed on once, and everything ending when it is turned off.
func TestVisitorsWatch(t *testing.T) {
	fms := newDisplayFms(t)
	defer close(fms.say)
	visitors := visitorsForTest(t, fms.URL)
	yes, no, shown := true, false, []string{"gate"}
	on(t, visitors, visitorChange{Anyone: &yes, Cameras: &yes, Shown: &shown})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go visitors.score.run(ctx)
	server := httptest.NewServer(visitors)
	defer server.Close()
	assert.Eventually(t, visitors.score.works, 5*time.Second, 10*time.Millisecond)
	assert.Eventually(t, func() bool {
		visitors.score.mutex.Lock()
		defer visitors.score.mutex.Unlock()
		return strings.Contains(string(visitors.score.states["matchTime"]), "2")
	}, 5*time.Second, 10*time.Millisecond)

	dial := func(path string) *websocket.Conn {
		connection, _, err := websocket.DefaultDialer.Dial("ws"+server.URL[4:]+path, nil)
		if !assert.Nil(t, err) {
			t.FailNow()
		}
		t.Cleanup(func() { _ = connection.Close() })
		_ = connection.SetReadDeadline(time.Now().Add(8 * time.Second))
		return connection
	}
	hears := func(connection *websocket.Conn, want string) {
		_, text, err := connection.ReadMessage()
		assert.Nil(t, err)
		assert.Equal(t, want, string(text))
	}
	first, second := dial(audiencePath+"/websocket?displayId=7"), dial(audiencePath+"/websocket")
	for _, one := range []*websocket.Conn{first, second} {
		hears(one, `{"type":"game","data":1}`)
		hears(one, `{"type":"matchTime","data":2}`)
	}
	fms.say <- `{"type":"reload","data":null}`
	fms.say <- `{"type":"playSound","data":"start"}`
	hears(first, `{"type":"playSound","data":"start"}`)
	hears(second, `{"type":"playSound","data":"start"}`)
	sockets := 0
	for _, path := range fms.paths() {
		if strings.Contains(path, "/websocket") {
			sockets++
		}
	}
	assert.Equal(t, 1, sockets, "however many watch")

	for range 3 {
		answer, err := http.Get(server.URL + "/displays/audience?displayId=" + url.QueryEscape("mine&x=1"))
		assert.Nil(t, err)
		_ = answer.Body.Close()
		assert.Equal(t, http.StatusOK, answer.StatusCode)
	}
	pages := 0
	for _, path := range fms.paths() {
		assert.NotContains(t, path, "mine")
		if strings.HasPrefix(path, audiencePath+"?") {
			pages++
		}
	}
	assert.Equal(t, 1, pages)

	live := dial("/live/gate")
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		for {
			select {
			case <-stop:
				return
			case <-time.After(50 * time.Millisecond):
				visitors.receiver.feeds["gate"].video.send([]byte("piece"))
			}
		}
	}()
	hears(live, "piece")
	assert.Nil(t, visitors.change(visitorChange{On: &no}))
	for _, one := range []*websocket.Conn{first, live} {
		var err error
		for err == nil {
			_, _, err = one.ReadMessage()
		}
		assert.NotContains(t, err.Error(), "timeout", "it goes on after it was turned off")
	}
}

func TestVisitorVideosHaveAnEnd(t *testing.T) {
	visitors := visitorsForTest(t, "")
	yes, shown := true, []string{"gate"}
	on(t, visitors, visitorChange{Anyone: &yes, Cameras: &yes, Shown: &shown})
	visitors.videos = maxVisitorVideos
	assert.Equal(t, http.StatusServiceUnavailable, visit(visitors, "GET", "/live/gate", "").Code)
	assert.Equal(t, http.StatusOK, visit(visitors, "GET", "/picture/gate", "").Code)
	full := newBucket(10, 20)
	now := time.Now()
	assert.True(t, full.take(20, now))
	assert.False(t, full.take(1, now))
	assert.True(t, full.take(10, now.Add(time.Second)))
}

func TestVisitorsServeOnlyWhileOn(t *testing.T) {
	visitors := visitorsForTest(t, "")
	visitors.listen = "127.0.0.1:18800"
	ctx, cancel := context.WithCancel(context.Background())
	ended := make(chan struct{})
	go func() { visitors.Run(ctx); close(ended) }()
	answers := func() bool {
		answer, err := http.Get("http://127.0.0.1:18800/page/icon.svg")
		if err == nil {
			_ = answer.Body.Close()
		}
		return err == nil && answer.StatusCode == http.StatusOK
	}
	assert.False(t, answers())
	no := false
	for range 2 {
		on(t, visitors, visitorChange{})
		assert.Eventually(t, answers, 5*time.Second, 20*time.Millisecond)
		assert.Nil(t, visitors.change(visitorChange{On: &no}))
		assert.Eventually(t, func() bool { return !answers() }, 5*time.Second, 20*time.Millisecond)
	}
	cancel()
	<-ended
	var kept VisitorSettings
	data, err := os.ReadFile(visitors.path)
	assert.Nil(t, err)
	assert.Nil(t, json.Unmarshal(data, &kept))
	assert.False(t, kept.On)
}
