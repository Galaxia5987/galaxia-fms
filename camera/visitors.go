// The watch page: the cameras live, with the FMS's audience display on top, for people on another network, such as a screen
// in the workshop on the school's network. It is a server of its own on a port of its own, so that a router can let that
// one port through and nothing else. Off until somebody turns it on at this computer.
//
// Everything that people there can get is listed in serveOutside and in allowedFile. Nothing else of this program or of
// the FMS may be reached through it: no recordings, no earlier pictures, no page that changes something.

package camera

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/DavidMasin/galaxia-fms/look"
	"io"
	"log"
	"math/big"
	"net"
	"net/http"
	"net/netip"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// VisitorsPort is the port of the watch page.
const VisitorsPort = 8800

const (
	visitorCookie     = "galaxia_watch"
	visitorCookieDays = 180
	visitorCodeDigits = 8
	// Wrong codes, from one address and from all of them together, in triesWindow.
	triesEach   = 10
	triesAll    = 100
	triesWindow = 10 * time.Minute
	// A camera's video is about 4 Mbit/s, and the robot is driven through the same 100 Mbit/s cable. Whoever comes after
	// these gets a picture a second instead.
	maxVisitorVideos   = 10
	visitorPictureRate = 2 << 20 // Bytes a second, for all pictures together.
	maxVisitorScores   = 100
	maxVisitorSockets  = 300
	watchingLasts      = 10 * time.Second
)

//go:embed visitors
var visitorFiles embed.FS

// What the watch page itself is made of, by its path there.
var visitorPageFiles = map[string]string{
	"/page/visitors.js": "visitors/visitors.js", "/page/player.js": "static/player.js", "/page/icon.svg": "static/icon.svg",
}

// VisitorSettings is what a person chose about the watch page.
type VisitorSettings struct {
	On      bool     `json:"on"`
	Cameras bool     `json:"cameras"` // Off: only the audience display.
	Shown   []string `json:"shown"`   // The cameras that somebody ticked. One that is new stays off until then.
	Anyone  bool     `json:"anyone"`  // Nobody is asked for the code.
	Code    string   `json:"code"`
	Secret  string   `json:"secret"`  // Makes the cookies of those who gave the code.
	Address string   `json:"address"` // The router's address on the other network, for the link.
}

// Visitors serves the watch page.
type Visitors struct {
	// OpenFirewall lets other networks reach the port, and FirewallIsOpen says whether they do; nil where there is no need.
	OpenFirewall   func() error
	FirewallIsOpen func() bool

	receiver *Receiver
	score    *scoreRelay // nil without an FMS.
	path     string
	listen   string
	changed  chan struct{}
	now      func() time.Time
	pictures *bucket

	mutex    sync.Mutex
	settings VisitorSettings
	problem  string
	videos   int
	tries    map[string][]time.Time
	watching map[string]time.Time
}

// NewVisitors reads what was chosen from the file at path. fms is the FMS's address, or "".
func NewVisitors(receiver *Receiver, path, address string, port int, fms string) (*Visitors, error) {
	visitors := &Visitors{receiver: receiver, path: path, listen: net.JoinHostPort(address, strconv.Itoa(port)),
		changed: make(chan struct{}, 1), now: time.Now, pictures: newBucket(visitorPictureRate, 2*visitorPictureRate),
		tries: map[string][]time.Time{}, watching: map[string]time.Time{}}
	if fms != "" {
		visitors.score = newScoreRelay(fms)
	}
	data, err := os.ReadFile(path)
	if err == nil && json.Unmarshal(data, &visitors.settings) != nil {
		// A broken file must not open what was closed.
		visitors.settings = VisitorSettings{}
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if visitors.settings.Code == "" || visitors.settings.Secret == "" {
		visitors.settings.newCode()
	}
	return visitors, nil
}

// newCode makes another code, and everybody has to give it anew.
func (settings *VisitorSettings) newCode() {
	most := new(big.Int).Exp(big.NewInt(10), big.NewInt(visitorCodeDigits), nil)
	number, err := rand.Int(rand.Reader, most)
	if err != nil {
		panic(err) // Go's own documentation: it never happens.
	}
	secret := make([]byte, 32)
	_, _ = rand.Read(secret)
	settings.Code, settings.Secret = fmt.Sprintf("%0*d", visitorCodeDigits, number), hex.EncodeToString(secret)
}

func (settings *VisitorSettings) pass() string {
	sum := hmac.New(sha256.New, []byte(settings.Secret))
	_, _ = io.WriteString(sum, "watch "+settings.Code)
	return hex.EncodeToString(sum.Sum(nil))
}

func (visitors *Visitors) chosen() VisitorSettings {
	visitors.mutex.Lock()
	defer visitors.mutex.Unlock()
	settings := visitors.settings
	settings.Shown = slices.Clone(settings.Shown)
	return settings
}

// Run serves the watch page while it is on.
func (visitors *Visitors) Run(ctx context.Context) {
	for ctx.Err() == nil {
		if !visitors.chosen().On {
			select {
			case <-ctx.Done():
			case <-visitors.changed:
			}
			continue
		}
		err := visitors.serve(ctx)
		visitors.say(err)
		if err != nil {
			log.Printf("The watch page does not run: %v", err)
			select {
			case <-ctx.Done():
			case <-visitors.changed:
			case <-time.After(5 * time.Second):
			}
		}
	}
}

func (visitors *Visitors) say(err error) {
	visitors.mutex.Lock()
	defer visitors.mutex.Unlock()
	visitors.problem = ""
	if err != nil {
		visitors.problem = "The watch page could not start: " + err.Error()
	}
}

// serve runs the page until it is turned off.
func (visitors *Visitors) serve(ctx context.Context) error {
	listener, err := net.Listen("tcp", visitors.listen)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	visitors.say(nil)
	if visitors.score != nil {
		go visitors.score.run(ctx)
	}
	server := &http.Server{
		Handler: visitors, ReadTimeout: 10 * time.Second, WriteTimeout: 60 * time.Second, IdleTimeout: 30 * time.Second,
		MaxHeaderBytes: 16 << 10, BaseContext: func(net.Listener) context.Context { return ctx },
		ErrorLog: log.New(io.Discard, "", 0), // Whoever knocks there must not fill the log.
	}
	go func() {
		defer server.Close()
		for {
			select {
			case <-ctx.Done():
				return
			case <-visitors.changed:
				if !visitors.chosen().On {
					return
				}
			}
		}
	}()
	err = server.Serve(&fewConnections{Listener: listener, free: make(chan struct{}, maxVisitorSockets)})
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

// shown are the cameras that visitors may see now. One with something to blur is never among them: live video goes out
// as it is, and what covers a place on our own pages is only drawn over it there.
func (visitors *Visitors) shown() []visitorCamera {
	settings := visitors.chosen()
	cameras := []visitorCamera{}
	if !settings.On || !settings.Cameras {
		return cameras
	}
	for _, one := range visitors.cameras() {
		if one.Shown && one.Why == "" {
			cameras = append(cameras, one)
		}
	}
	return cameras
}

// visitorCamera is a camera as the watch page and its settings know it.
type visitorCamera struct {
	Name  string `json:"name"`
	Label string `json:"label"`
	Live  bool   `json:"live"`
	Shown bool   `json:"shown"`
	Why   string `json:"why,omitempty"` // Why it cannot be shown.
}

func (visitors *Visitors) cameras() []visitorCamera {
	settings, cameras := visitors.chosen(), []visitorCamera{}
	for _, one := range visitors.receiver.status().Cameras {
		camera := visitorCamera{Name: one.Name, Label: one.Label, Live: one.Live, Shown: slices.Contains(settings.Shown, one.Name)}
		if camera.Label == "" {
			camera.Label = one.Name
		}
		if recorder := visitors.receiver.Recorder; recorder != nil {
			if blurred, err := recorder.blur.choices.For(one.Name); err != nil {
				camera.Why = unreadBlur
			} else if len(blurred.Areas) > 0 || blurred.Faces && !blurred.FacesLive {
				camera.Why = "It has something to blur, and live video on the watch page cannot be blurred."
			}
		}
		cameras = append(cameras, camera)
	}
	return cameras
}

func (visitors *Visitors) shows(name string) bool {
	return slices.ContainsFunc(visitors.shown(), func(one visitorCamera) bool { return one.Name == name })
}

// knows says whether the request comes from somebody who may watch.
func (visitors *Visitors) knows(r *http.Request) bool {
	settings := visitors.chosen()
	if !settings.On {
		return false
	}
	if settings.Anyone {
		return true
	}
	cookie, err := r.Cookie(visitorCookie)
	return err == nil && hmac.Equal([]byte(cookie.Value), []byte(settings.pass()))
}

// ServeHTTP answers people on the other network.
func (visitors *Visitors) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	address, err := netip.ParseAddrPort(r.RemoteAddr)
	ip := address.Addr().Unmap()
	// A router that lets the whole internet in was set up wrongly.
	if err != nil || !ip.IsPrivate() && !ip.IsLoopback() {
		http.Error(w, "only from the school's or the field's network", http.StatusForbidden)
		return
	}
	// By an address and not by a name, which a page on the internet could point here.
	host := r.Host
	if name, _, err := net.SplitHostPort(r.Host); err == nil {
		host = name
	}
	if _, err := netip.ParseAddr(host); err != nil && host != "localhost" {
		http.Error(w, "open this page by its address, such as http://192.168.1.20:8800", http.StatusForbidden)
		return
	}
	header := w.Header()
	header.Set("Cache-Control", "no-store")
	header.Set("X-Content-Type-Options", "nosniff")
	header.Set("X-Frame-Options", "SAMEORIGIN")
	header.Set("Referrer-Policy", "no-referrer") // The link has the code in it.
	if r.URL.Path == "/enter" && (r.Method == http.MethodGet || r.Method == http.MethodPost) {
		visitors.enter(w, r, ip.String())
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "this page only shows", http.StatusMethodNotAllowed)
		return
	}
	// These say nothing of the field, and the page that asks for the code needs them.
	if name, ok := strings.CutPrefix(r.URL.Path, "/page/"); ok {
		if file := visitorPageFiles[r.URL.Path]; file != "" {
			serveVisitorFile(w, file)
		} else if !slices.Contains(look.Paths, name) || !look.Serve(w, name) {
			http.NotFound(w, r)
		}
		return
	}
	if !visitors.knows(r) {
		if r.URL.Path == "/" {
			w.WriteHeader(http.StatusUnauthorized)
			serveVisitorFile(w, "visitors/code.html")
			return
		}
		http.Error(w, "give the code first", http.StatusUnauthorized)
		return
	}
	visitors.serveOutside(w, r, ip.String())
}

// serveOutside is everything that somebody who may watch can get, beside the files of the page itself.
func (visitors *Visitors) serveOutside(w http.ResponseWriter, r *http.Request, ip string) {
	path := r.URL.Path
	switch {
	case path == "/":
		serveVisitorFile(w, "visitors/visitors.html")
	case path == "/now.json":
		visitors.note(ip)
		answerJson(w, http.StatusOK, struct {
			Cameras  []visitorCamera `json:"cameras"`
			Audience bool            `json:"audience"`
		}{visitors.shown(), visitors.score != nil && visitors.score.works()})
	case strings.HasPrefix(path, "/live/"):
		visitors.video(w, r, strings.TrimPrefix(path, "/live/"))
	case strings.HasPrefix(path, "/picture/"):
		visitors.picture(w, r, strings.TrimPrefix(path, "/picture/"))
	case path == "/api/v1/time":
		// As the FMS answers, without asking it: the countdown on the display is by its clock.
		now := visitors.now().UTC()
		if visitors.receiver.Fms != nil {
			now = now.Add(visitors.receiver.Fms.ahead())
		}
		answerJson(w, http.StatusOK,
			map[string]any{"t": now.UnixMilli(), "us": now.UnixMicro(), "iso": now.Format(time.RFC3339Nano)})
	case path == audiencePath+"/websocket" && visitors.score != nil:
		visitors.score.pass(w, r, func() bool { return visitors.knows(r) })
	case visitors.score != nil && allowedFile(path):
		visitors.score.file(w, r)
	default:
		http.NotFound(w, r)
	}
}

func serveVisitorFile(w http.ResponseWriter, name string) {
	files := visitorFiles
	if strings.HasPrefix(name, "static/") {
		files = staticFiles
	}
	data, _ := files.ReadFile(name)
	kind := "text/html; charset=utf-8"
	if at := strings.LastIndexByte(name, '.'); staticTypes[name[at:]] != "" {
		kind = staticTypes[name[at:]]
	}
	w.Header().Set("Content-Type", kind)
	_, _ = w.Write(data)
}

func (visitors *Visitors) video(w http.ResponseWriter, r *http.Request, name string) {
	if !visitors.shows(name) {
		http.NotFound(w, r)
		return
	}
	visitors.mutex.Lock()
	full := visitors.videos >= maxVisitorVideos
	if !full {
		visitors.videos++
	}
	visitors.mutex.Unlock()
	if full {
		// The page goes on with pictures, and asks again.
		http.Error(w, "too many people are watching the video", http.StatusServiceUnavailable)
		return
	}
	defer func() {
		visitors.mutex.Lock()
		visitors.videos--
		visitors.mutex.Unlock()
	}()
	visitors.receiver.sendVideo(w, r, name, func() bool { return visitors.knows(r) && visitors.shows(name) })
}

func (visitors *Visitors) picture(w http.ResponseWriter, r *http.Request, name string) {
	if !visitors.shows(name) {
		http.NotFound(w, r)
		return
	}
	picture := visitors.receiver.newestPicture(name)
	if picture == nil {
		http.NotFound(w, r)
		return
	}
	if !visitors.pictures.take(float64(len(picture)), visitors.now()) {
		http.Error(w, "too many people are watching", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	_, _ = w.Write(picture)
}

// enter takes the code, from the page's form or from a link with it.
func (visitors *Visitors) enter(w http.ResponseWriter, r *http.Request, ip string) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<10)
	given := strings.Map(func(letter rune) rune {
		if letter >= '0' && letter <= '9' {
			return letter
		}
		return -1
	}, r.FormValue("code"))
	settings := visitors.chosen()
	if !settings.On {
		http.NotFound(w, r)
		return
	}
	switch {
	case visitors.knows(r):
	case !visitors.mayTry(ip):
		http.Redirect(w, r, "/?wait=1", http.StatusSeeOther)
		return
	case !hmac.Equal([]byte(given), []byte(settings.Code)):
		http.Redirect(w, r, "/?wrong=1", http.StatusSeeOther)
		return
	default:
		visitors.mutex.Lock()
		delete(visitors.tries, ip)
		visitors.mutex.Unlock()
		http.SetCookie(w, &http.Cookie{Name: visitorCookie, Value: settings.pass(), Path: "/", HttpOnly: true,
			SameSite: http.SameSiteLaxMode, MaxAge: visitorCookieDays * 24 * 3600})
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// mayTry counts a try of the code, and says whether it is still one of few.
func (visitors *Visitors) mayTry(ip string) bool {
	visitors.mutex.Lock()
	defer visitors.mutex.Unlock()
	now, all := visitors.now(), 0
	for other, times := range visitors.tries {
		times = slices.DeleteFunc(times, func(at time.Time) bool { return now.Sub(at) > triesWindow })
		if len(times) == 0 {
			delete(visitors.tries, other)
			continue
		}
		visitors.tries[other] = times
		all += len(times)
	}
	if len(visitors.tries[ip]) >= triesEach || all >= triesAll {
		return false
	}
	visitors.tries[ip] = append(visitors.tries[ip], now)
	return true
}

func (visitors *Visitors) note(ip string) {
	visitors.mutex.Lock()
	defer visitors.mutex.Unlock()
	now := visitors.now()
	for other, at := range visitors.watching {
		if now.Sub(at) > watchingLasts {
			delete(visitors.watching, other)
		}
	}
	visitors.watching[ip] = now
}

// serveSettings answers the page on this computer where the watch page is turned on. ServeHTTP of the receiver lets only
// this computer get here.
func (visitors *Visitors) serveSettings(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/visitors":
		serveVisitorFile(w, "visitors/settings.html")
	case r.Method == http.MethodGet && r.URL.Path == "/visitors.json":
		answerJson(w, http.StatusOK, visitors.tell())
	case r.Method == http.MethodPost && r.URL.Path == "/api/visitors":
		// Another site's page may not send this type without asking.
		if r.Header.Get("Content-Type") != "application/json" {
			http.Error(w, "send JSON with POST", http.StatusUnsupportedMediaType)
			return
		}
		var asked visitorChange
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&asked) != nil {
			http.Error(w, "this is not JSON", http.StatusBadRequest)
			return
		}
		if err := visitors.change(asked); err != nil {
			http.Error(w, err.Error(), http.StatusConflict)
			return
		}
		answerJson(w, http.StatusOK, visitors.tell())
	default:
		http.NotFound(w, r)
	}
}

type visitorsTold struct {
	On        bool            `json:"on"`
	Cameras   bool            `json:"cameras"`
	Anyone    bool            `json:"anyone"`
	Code      string          `json:"code"`
	Address   string          `json:"address"`
	List      []visitorCamera `json:"list"`
	Port      string          `json:"port"`
	Addresses []string        `json:"addresses"` // Of this computer.
	Watching  int             `json:"watching"`
	Audience  bool            `json:"audience"` // The FMS's audience display can be shown now.
	Firewall  bool            `json:"firewall"` // Windows lets others in.
	Problem   string          `json:"problem"`
}

func (visitors *Visitors) tell() visitorsTold {
	settings := visitors.chosen()
	_, port, _ := net.SplitHostPort(visitors.listen)
	told := visitorsTold{On: settings.On, Cameras: settings.Cameras, Anyone: settings.Anyone, Code: settings.Code,
		Address: settings.Address, List: visitors.cameras(), Port: port, Addresses: []string{}, Firewall: true,
		Audience: visitors.score != nil && visitors.score.works()}
	for _, one := range ownAddresses() {
		told.Addresses = append(told.Addresses, one.String())
	}
	if settings.On && visitors.FirewallIsOpen != nil {
		told.Firewall = visitors.FirewallIsOpen()
	}
	visitors.mutex.Lock()
	defer visitors.mutex.Unlock()
	told.Problem = visitors.problem
	// The field's router leads to this computer's address there.
	if told.Problem == "" && settings.On && settings.Address != "" && len(visitors.receiver.ownField()) == 0 {
		told.Problem = "This computer is not on the field's network now, so nobody can come in through the router. In FMS mode a " +
			"driver station computer is only on its team's network. The watch page works again in normal mode."
	}
	for _, at := range visitors.watching {
		if visitors.now().Sub(at) <= watchingLasts {
			told.Watching++
		}
	}
	return told
}

// visitorChange is what the page asks to change; what is missing stays.
type visitorChange struct {
	On       *bool     `json:"on"`
	Cameras  *bool     `json:"cameras"`
	Anyone   *bool     `json:"anyone"`
	Shown    *[]string `json:"shown"`
	Address  *string   `json:"address"`
	NewCode  bool      `json:"new_code"`
	Firewall bool      `json:"firewall"` // Ask Windows again to let others in.
}

func (visitors *Visitors) change(asked visitorChange) error {
	if asked.Address != nil && *asked.Address != "" {
		address, err := netip.ParseAddr(strings.TrimSpace(*asked.Address))
		if err != nil || !address.Is4() || !address.IsPrivate() {
			return errors.New("give the router's address on the school's network, such as 192.168.1.20")
		}
	}
	if asked.Shown != nil {
		for _, name := range *asked.Shown {
			if !ValidName(name) {
				return errors.New("there is no such camera")
			}
		}
	}
	visitors.mutex.Lock()
	next := visitors.settings
	set := func(field *bool, value *bool) {
		if value != nil {
			*field = *value
		}
	}
	set(&next.On, asked.On)
	set(&next.Cameras, asked.Cameras)
	set(&next.Anyone, asked.Anyone)
	if asked.Shown != nil {
		next.Shown = *asked.Shown
	}
	if asked.Address != nil {
		next.Address = strings.TrimSpace(*asked.Address)
	}
	if asked.NewCode {
		next.newCode()
	}
	data, err := json.MarshalIndent(next, "", "  ")
	if err == nil {
		err = keepFile(visitors.path, data)
	}
	if err != nil {
		// Turning something off holds all the same, until this program starts again.
		if asked.On != nil && !*asked.On {
			visitors.settings.On = false
		}
		if asked.Cameras != nil && !*asked.Cameras {
			visitors.settings.Cameras = false
		}
	} else {
		visitors.settings = next
	}
	visitors.mutex.Unlock()
	select {
	case visitors.changed <- struct{}{}:
	default:
	}
	if err != nil {
		return fmt.Errorf("this could not be kept for the next start: %s", plainDisk(err))
	}
	if (asked.Firewall || asked.On != nil && *asked.On) && visitors.OpenFirewall != nil {
		go func() {
			// Windows asks a person, which takes as long as it takes. The page shows how it went.
			if err := visitors.OpenFirewall(); err != nil {
				log.Printf("Windows' firewall keeps others from the watch page: %v", err)
			}
		}()
	}
	return nil
}

// fewConnections takes no more connections than it has room for, so that nobody can use this computer up.
type fewConnections struct {
	net.Listener
	free chan struct{}
}

func (few *fewConnections) Accept() (net.Conn, error) {
	for {
		connection, err := few.Listener.Accept()
		if err != nil {
			return nil, err
		}
		select {
		case few.free <- struct{}{}:
			return &countedConnection{Conn: connection, free: few.free}, nil
		default:
			_ = connection.Close()
		}
	}
}

type countedConnection struct {
	net.Conn
	once sync.Once
	free chan struct{}
}

func (one *countedConnection) Close() error {
	one.once.Do(func() { <-one.free })
	return one.Conn.Close()
}

// bucket lets so much through a second, and a little more at once.
type bucket struct {
	mutex            sync.Mutex
	rate, most, have float64
	at               time.Time
}

func newBucket(rate, most float64) *bucket { return &bucket{rate: rate, most: most, have: most} }

func (bucket *bucket) take(amount float64, now time.Time) bool {
	bucket.mutex.Lock()
	defer bucket.mutex.Unlock()
	if !bucket.at.IsZero() {
		bucket.have = min(bucket.most, bucket.have+max(0, now.Sub(bucket.at).Seconds())*bucket.rate)
	}
	bucket.at = now
	if bucket.have < amount {
		return false
	}
	bucket.have -= amount
	return true
}
