// The FMS's audience display for the watch page. This program is one more display of the FMS, and passes what it hears on:
// however many people watch, the FMS has one of them, and nobody on the other network reaches the FMS itself.

package camera

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/gorilla/websocket"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
)

const (
	audiencePath = "/displays/audience"
	// As the page of the audience display is asked for: nothing behind the score, so that the cameras show.
	audienceOptions = "audioLatencyMs=0&background=transparent&countdown=overlay&displayId=watch-page&nickname=Watch+page" +
		"&overlayLocation=bottom&reversed=false&sound=false&zoomFactor=1"
	maxAudienceFile  = 8 << 20
	maxAudienceFiles = 48 << 20
	audienceFileOld  = time.Minute
	audiencePageOld  = 3 * time.Second
	// Files asked of the FMS in a second: a new visitor's page needs about forty, once for all of them.
	audienceAsks = 60
)

// What a visitor's display hears, in the order in which a new one gets it. Others, such as the FMS telling this display to
// become another one, stay here. playSound is for the moment and not for who comes later.
var audienceStates = []string{"game", "audienceDisplayMode", "countdown", "matchLoad", "matchTime", "realtimeScore",
	"scorePosted", "allianceSelection", "lowerThird"}

// The files of the audience display. /static/ of the FMS also has the robots' logs, so its folders are named here.
var audienceFile = regexp.MustCompile(`^/static/(css|js|img|audio)/[A-Za-z0-9_-][A-Za-z0-9_./ -]*\.` +
	`(css|js|png|jpe?g|gif|svg|ico|webp|woff2?|wav|mp3|ogg|json)$|^/api/(bracket/svg|sponsor_slides)$|` +
	`^/api/teams/[0-9]{1,5}/avatar$`)

func allowedFile(path string) bool {
	return path == audiencePath || audienceFile.MatchString(path) && !strings.Contains(path, "..")
}

type audienceKept struct {
	data []byte
	kind string
	at   time.Time
}

type scoreRelay struct {
	address string // Of the FMS, as http://10.0.100.5:8080.
	client  *http.Client
	asks    *bucket

	mutex    sync.Mutex
	on       bool
	states   map[string][]byte
	visitors map[chan []byte]bool

	fileMutex sync.Mutex
	files     map[string]audienceKept
	size      int
}

func newScoreRelay(address string) *scoreRelay {
	return &scoreRelay{address: strings.TrimSuffix(address, "/"), states: map[string][]byte{},
		visitors: map[chan []byte]bool{}, files: map[string]audienceKept{}, asks: newBucket(audienceAsks, 3*audienceAsks),
		client: &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{MaxConnsPerHost: 4}, // And no proxy.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
	}
}

func (relay *scoreRelay) works() bool {
	relay.mutex.Lock()
	defer relay.mutex.Unlock()
	return relay.on && relay.states["game"] != nil
}

// run hears the FMS until the context ends, and looks for it again whenever it is gone.
func (relay *scoreRelay) run(ctx context.Context) {
	for ctx.Err() == nil {
		relay.hear(ctx)
		select {
		case <-ctx.Done():
		case <-time.After(3 * time.Second):
		}
	}
}

func (relay *scoreRelay) hear(ctx context.Context) {
	dialer := websocket.Dialer{HandshakeTimeout: 5 * time.Second}
	connection, _, err := dialer.DialContext(ctx, "ws"+strings.TrimPrefix(relay.address, "http")+audiencePath+
		"/websocket?"+audienceOptions, http.Header{"User-Agent": {"galaxia-camera"}})
	if err != nil {
		return
	}
	ended := make(chan struct{})
	defer close(ended)
	go func() {
		select {
		case <-ctx.Done():
		case <-ended:
		}
		_ = connection.Close()
	}()
	relay.mutex.Lock()
	relay.on = true
	relay.mutex.Unlock()
	defer relay.lost()
	connection.SetReadLimit(maxAudienceFile)
	for {
		// The FMS says something every ten seconds.
		_ = connection.SetReadDeadline(time.Now().Add(25 * time.Second))
		_, text, err := connection.ReadMessage()
		if err != nil {
			return
		}
		relay.take(text)
	}
}

func (relay *scoreRelay) take(text []byte) {
	var message struct {
		Type string `json:"type"`
	}
	if json.Unmarshal(text, &message) != nil {
		return
	}
	isState := false
	for _, kind := range audienceStates {
		isState = isState || kind == message.Type
	}
	if !isState && message.Type != "playSound" && message.Type != "ping" {
		return
	}
	relay.mutex.Lock()
	defer relay.mutex.Unlock()
	if isState {
		relay.states[message.Type] = text
	}
	for visitor := range relay.visitors {
		select {
		case visitor <- text:
		default: // Too slow to follow. Its page connects again, and begins with what is now.
			delete(relay.visitors, visitor)
			close(visitor)
		}
	}
}

// lost ends the visitors' connections too: an old score must not stay on a wall.
func (relay *scoreRelay) lost() {
	relay.mutex.Lock()
	defer relay.mutex.Unlock()
	relay.on, relay.states = false, map[string][]byte{}
	for visitor := range relay.visitors {
		delete(relay.visitors, visitor)
		close(visitor)
	}
}

// pass is the audience display's websocket for one visitor, for as long as still says so.
func (relay *scoreRelay) pass(w http.ResponseWriter, r *http.Request, still func() bool) {
	messages := make(chan []byte, 128)
	relay.mutex.Lock()
	ready := relay.on && relay.states["game"] != nil && len(relay.visitors) < maxVisitorScores
	if ready {
		for _, kind := range audienceStates {
			if text := relay.states[kind]; text != nil {
				messages <- text
			}
		}
		relay.visitors[messages] = true
	}
	relay.mutex.Unlock()
	if !ready {
		http.Error(w, "the audience display is not there now", http.StatusServiceUnavailable)
		return
	}
	leave := func() {
		relay.mutex.Lock()
		defer relay.mutex.Unlock()
		if relay.visitors[messages] {
			delete(relay.visitors, messages)
			close(messages)
		}
	}
	defer leave()
	connection, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return // It has answered already.
	}
	defer connection.Close()
	go func() {
		// A display says nothing; this only notices that it has gone.
		connection.SetReadLimit(1024)
		for {
			if _, _, err := connection.NextReader(); err != nil {
				leave()
				return
			}
		}
	}()
	check := time.NewTicker(2 * time.Second)
	defer check.Stop()
	for {
		select {
		case text, ok := <-messages:
			_ = connection.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if !ok || connection.WriteMessage(websocket.TextMessage, text) != nil {
				return
			}
		case <-check.C:
			if !still() {
				return
			}
		}
	}
}

// file answers with one of the audience display's files, which the FMS is asked for once a minute at most.
func (relay *scoreRelay) file(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	old, query := audienceFileOld, ""
	switch path {
	case audiencePath: // Always the same page, whatever a visitor asks for.
		old, query = audiencePageOld, audienceOptions
	case "/api/bracket/svg":
		old, query = audiencePageOld, "activeMatch=saved"
	}
	relay.fileMutex.Lock()
	kept, ok := relay.files[path]
	relay.fileMutex.Unlock()
	if !ok || time.Since(kept.at) > old {
		if !relay.asks.take(1, time.Now()) {
			http.Error(w, "too many people are watching", http.StatusServiceUnavailable)
			return
		}
		fetched, status := relay.fetch(r.Context(), path, query)
		if status != http.StatusOK {
			http.Error(w, "the FMS has no such file now", status)
			return
		}
		relay.keep(path, fetched)
		kept = fetched
	}
	w.Header().Set("Content-Type", kept.kind)
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(kept.data)) // Safari asks for sounds in parts.
}

// fetch asks the FMS as any display does: without this program's token, so that nothing comes that needs a login.
func (relay *scoreRelay) fetch(ctx context.Context, path, query string) (audienceKept, int) {
	address := relay.address + (&url.URL{Path: path, RawQuery: query}).String()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return audienceKept{}, http.StatusBadGateway
	}
	request.Header.Set("User-Agent", "galaxia-camera")
	response, err := relay.client.Do(request)
	if err != nil {
		return audienceKept{}, http.StatusBadGateway
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return audienceKept{}, http.StatusNotFound
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, maxAudienceFile+1))
	if err != nil || len(data) > maxAudienceFile {
		return audienceKept{}, http.StatusBadGateway
	}
	return audienceKept{data, response.Header.Get("Content-Type"), time.Now()}, http.StatusOK
}

func (relay *scoreRelay) keep(path string, file audienceKept) {
	relay.fileMutex.Lock()
	defer relay.fileMutex.Unlock()
	relay.size += len(file.data) - len(relay.files[path].data)
	if relay.size > maxAudienceFiles {
		clear(relay.files)
		relay.size = len(file.data)
	}
	relay.files[path] = file
}
