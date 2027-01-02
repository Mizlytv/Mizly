package main

// Listen along: the film plays on a TV or a computer, and a phone plays only its sound, in a language of its own.
// The player here leads and says where it is. A phone scans a code, needs no app and no sign-in, and gets this one film's sound for as long as it plays.
// With another code a phone is the remote of this player instead. That one stays between films.

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	mostEars  = 8                // phones on one film
	quietEars = 30 * time.Second // after this long without a word from the player, it's over
	mostRest  = time.Hour        // how long a remote waits for the next film
	earsKbps  = 500              // the smallest picture a media server makes, because few can send a film's sound alone
)

type listening struct {
	key, user string
	steer     string // the key for a remote, which may also tell the player what to do
	orders    chan object
	rested    time.Time // since when nothing plays, or zero
	now       playerNow
	on        Adapter
	item      *Item
	file      string // which of several files of the title
	step      int    // goes up with every other film
	at, rate  float64
	paused    bool
	when      float64 // on this device's clock, when the player was there
	heard     time.Time
	ears      map[string]*ear
}

// playerNow is what a remote shows besides the place.
type playerNow struct {
	Length, Volume float64
	Audio, Sub     string
	Back, Ahead    int
}

// ear is one phone.
type ear struct {
	steers  bool
	changed chan struct{}
	play    *Play
	hub     string // its key there
}

type listens struct {
	mu   sync.Mutex
	all  map[string]*listening // by key
	door net.Listener          // inside an app: where phones at home come in
}

var earClock = time.Now()

// earNow is this device's clock for phones, in milliseconds.
func earNow() float64 { return float64(time.Since(earClock).Microseconds()) / 1000 }

func (l *listening) tell() { // call with mu held
	for _, e := range l.ears {
		select {
		case e.changed <- struct{}{}:
		default:
		}
	}
}

// view is all a phone hears about the film: nothing about the media server it's on. nil means it's over.
func (l *listening) view(steers bool) object {
	if !l.rested.IsZero() {
		if steers {
			return object{"idle": true, "step": l.step, "now": earNow()}
		}
		return nil
	}
	list := func(all []Track) []object {
		out := []object{}
		for _, t := range all {
			out = append(out, object{"id": t.ID, "label": t.Label, "lang": t.Lang, "default": t.Default})
		}
		return out
	}
	tracks := list(l.item.Audio)
	if steers {
		return object{"title": titleOf(l.item), "step": l.step, "at": l.at, "when": l.when, "now": earNow(), "paused": l.paused, "rate": l.rate, "tracks": tracks, "subs": list(l.item.Subs),
			"length": l.now.Length, "volume": l.now.Volume, "audio": l.now.Audio, "sub": l.now.Sub, "back": l.now.Back, "ahead": l.now.Ahead}
	}
	return object{"title": titleOf(l.item), "step": l.step, "at": l.at, "when": l.when, "now": earNow(), "paused": l.paused, "rate": l.rate, "tracks": tracks}
}

// listen hears from the player that leads: the first time it opens the film to phones, and then it says where it is.
func (a *App) listen(w http.ResponseWriter, r *http.Request, u *User) (any, error) {
	var d struct {
		Key, Server, ID, File string
		At, When, Rate        float64
		Paused, Over, Idle    bool
		playerNow
	}
	if err := read(w, r, &d); err != nil {
		return nil, err
	}
	s := a.ears
	s.mu.Lock()
	l := s.all[d.Key]
	if l != nil && l.user != u.ID {
		l = nil
	}
	same := l != nil && l.item.ID == d.ID && l.file == d.File && l.on.Conn().ID == d.Server
	s.mu.Unlock()
	if d.Over {
		if l != nil {
			a.hush(l)
		}
		return object{}, nil
	}
	if d.Key != "" && l == nil {
		return object{"over": true}, nil
	}
	if d.Idle && l != nil {
		s.mu.Lock()
		defer s.mu.Unlock()
		if l.heard = time.Now(); l.rested.IsZero() {
			l.rested = time.Now()
			l.step++
			for _, e := range l.ears {
				a.quiet(e)
			}
			l.tell()
		}
		return object{"key": l.key, "url": a.earsURL("listen", l.key), "steer": a.earsURL("remote", l.steer), "people": 0, "remotes": l.count(true), "now": earNow()}, nil
	}
	if !(d.At >= 0) || !(d.Rate >= .25 && d.Rate <= 8) {
		return nil, userError("Bad request")
	}
	var on Adapter
	var item *Item
	if !same {
		var err error
		if on, err = u.all.find(d.Server, d.ID, d.File); err != nil || d.ID == "" {
			return nil, errBadID
		}
		if item, err = on.Item(aboutFile(r.Context(), d.File), d.ID); err != nil {
			return nil, err
		}
	}
	if l == nil {
		if err := a.openEars(); err != nil {
			log.Print("no way in for phones: ", err)
			return nil, userError("Phones can't reach this device. Check that it's on your home network")
		}
		l = &listening{key: strings.ToLower(rand.Text()), steer: strings.ToLower(rand.Text()), orders: make(chan object, 16), user: u.ID, ears: map[string]*ear{}}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.all[l.key] == nil {
		if d.Key != "" { // it ended while the film was looked up
			return object{"over": true}, nil
		}
		for _, old := range s.all { // one film for each person
			if old.user == u.ID {
				go a.hush(old)
			}
		}
		s.all[l.key] = l
		go a.keepEars(l)
	}
	if item != nil {
		l.on, l.item, l.file = on, item, d.File
	}
	if item != nil || !l.rested.IsZero() {
		l.step++
	}
	l.rested, l.now = time.Time{}, d.playerNow
	now := earNow()
	if d.When <= 0 || d.When > now || d.When < now-5000 { // the first time the page doesn't know this clock yet
		d.When = now
	}
	l.at, l.when, l.rate, l.paused, l.heard = d.At, d.When, d.Rate, d.Paused, time.Now()
	l.tell()
	return object{"key": l.key, "url": a.earsURL("listen", l.key), "steer": a.earsURL("remote", l.steer), "people": l.count(false), "remotes": l.count(true), "now": now}, nil
}

func (l *listening) count(steers bool) (n int) { // call with mu held
	for _, e := range l.ears {
		if e.steers == steers {
			n++
		}
	}
	return n
}

// earOrders passes on what the remotes say, for as long as the player's page listens.
func (a *App) earOrders(w http.ResponseWriter, r *http.Request, u *User) (any, error) {
	a.ears.mu.Lock()
	l := a.ears.all[r.PathValue("key")]
	a.ears.mu.Unlock()
	if l == nil || l.user != u.ID {
		return nil, errGone
	}
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	out, lines := http.NewResponseController(w), json.NewEncoder(w)
	beat := time.NewTicker(10 * time.Second)
	defer beat.Stop()
	for order := (object{}); ; {
		out.SetWriteDeadline(time.Now().Add(15 * time.Second))
		if lines.Encode(order) != nil || out.Flush() != nil {
			return nil, nil
		}
		select {
		case order = <-l.orders:
		case <-beat.C:
			order = object{}
			a.ears.mu.Lock()
			over := a.ears.all[l.key] != l
			a.ears.mu.Unlock()
			if over {
				return nil, nil
			}
		case <-r.Context().Done():
			return nil, nil
		}
	}
}

// steer is one thing a remote wants.
func (a *App) steer(w http.ResponseWriter, r *http.Request) (any, error) {
	var d struct {
		Do, Audio string
		Sub       *string
		At, To    float64
	}
	if err := read(w, r, &d); err != nil {
		return nil, err
	}
	s := a.ears
	s.mu.Lock()
	defer s.mu.Unlock()
	l, steers := a.earsOf(r)
	if l == nil || !steers || l.ears[r.PathValue("ear")] == nil || !l.rested.IsZero() {
		return nil, errGone
	}
	has := func(all []Track, id string) bool {
		return slices.ContainsFunc(all, func(t Track) bool { return t.ID == id })
	}
	order := object{"do": d.Do}
	switch {
	case slices.Contains([]string{"play", "pause", "seek"}, d.Do) && d.At >= 0 && d.At <= 1e6:
		order["at"] = d.At
	case d.Do == "volume" && d.To >= 0 && d.To <= 1:
		order["to"] = d.To
	case d.Do == "tracks" && has(l.item.Audio, d.Audio):
		order["audio"] = d.Audio
	case d.Do == "tracks" && d.Sub != nil && *d.Sub == "":
		order["sub"] = nil
	case d.Do == "tracks" && d.Sub != nil && has(l.item.Subs, *d.Sub):
		order["sub"] = *d.Sub
	case d.Do == "stop":
	default:
		return nil, userError("Bad request")
	}
	select {
	case l.orders <- order:
	default: // the player's page is away
	}
	return object{}, nil
}

// keepEars keeps the sound coming until the film is over, and ends it when the player is gone.
func (a *App) keepEars(l *listening) {
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	for n := 1; ; n++ {
		<-tick.C
		s := a.ears
		s.mu.Lock()
		gone, over := s.all[l.key] != l, time.Since(l.heard) > quietEars || !l.rested.IsZero() && time.Since(l.rested) > mostRest
		plays := []*Play{}
		for _, e := range l.ears {
			if e.play != nil {
				plays = append(plays, e.play)
			}
		}
		s.mu.Unlock()
		if gone {
			return
		}
		if over {
			a.hush(l)
			return
		}
		if n%4 == 0 { // or the media server thinks nobody listens
			for _, p := range plays {
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				p.on.Ping(ctx, p)
				cancel()
			}
		}
	}
}

// hush ends it for every phone. The last one closes the way in.
func (a *App) hush(l *listening) {
	s := a.ears
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.all[l.key] != l {
		return
	}
	delete(s.all, l.key)
	l.tell()
	for _, e := range l.ears {
		a.quiet(e)
	}
	if len(s.all) == 0 && s.door != nil {
		s.door.Close()
		s.door = nil
	}
}

// quiet tells the media server that a phone stopped. Nothing is remembered as watched. Call with mu held.
func (a *App) quiet(e *ear) {
	p, key := e.play, e.hub
	if p == nil {
		return
	}
	e.play, e.hub = nil, ""
	a.hub.mu.Lock()
	delete(a.hub.plays, key)
	a.hub.mu.Unlock()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		p.on.Stop(ctx, p)
	}()
}

// ---------- phones

// earsOf finds what a phone has the key of, and whether that's the key of a remote. Call with mu held.
func (a *App) earsOf(r *http.Request) (l *listening, steers bool) {
	key := r.PathValue("key")
	if strings.HasPrefix(r.URL.Path, "/remote/") {
		for _, l := range a.ears.all {
			if l.steer == key {
				return l, true
			}
		}
		return nil, true
	}
	return a.ears.all[key], false
}

// hearWhere keeps telling a phone where the film is.
func (a *App) hearWhere(w http.ResponseWriter, r *http.Request) {
	s, id := a.ears, r.PathValue("ear")
	s.mu.Lock()
	l, steers := a.earsOf(r)
	if l == nil || !validID.MatchString(id) || l.ears[id] != nil && l.ears[id].steers != steers || l.ears[id] == nil && len(l.ears) >= mostEars {
		full := l != nil && len(l.ears) >= mostEars
		s.mu.Unlock()
		if full {
			reply(w, 429, object{"error": "Too many phones are connected"})
		} else {
			reply(w, 404, object{"error": "This film is over"})
		}
		return
	}
	e := &ear{steers: steers, changed: make(chan struct{}, 1)}
	if old := l.ears[id]; old != nil { // it lost its connection, and goes on with the same sound
		e.play, e.hub, old.play = old.play, old.hub, nil
	}
	l.ears[id] = e
	s.mu.Unlock()
	defer func() {
		time.AfterFunc(15*time.Second, func() { // a phone that changes networks comes back
			s.mu.Lock()
			defer s.mu.Unlock()
			if l.ears[id] == e {
				delete(l.ears, id)
				a.quiet(e)
			}
		})
	}()
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	out, lines := http.NewResponseController(w), json.NewEncoder(w)
	beat := time.NewTicker(10 * time.Second)
	defer beat.Stop()
	for {
		s.mu.Lock()
		var say object
		if s.all[l.key] == l && l.ears[id] == e {
			say = l.view(steers)
		}
		s.mu.Unlock()
		out.SetWriteDeadline(time.Now().Add(15 * time.Second))
		if say == nil {
			lines.Encode(object{"over": true})
			return
		}
		if lines.Encode(say) != nil || out.Flush() != nil {
			return
		}
		select {
		case <-e.changed:
		case <-beat.C:
		case <-r.Context().Done():
			return
		}
	}
}

// hearSound starts the film's sound for a phone, with the track it chose.
func (a *App) hearSound(w http.ResponseWriter, r *http.Request) (any, error) {
	var d struct{ Audio string }
	if err := read(w, r, &d); err != nil {
		return nil, err
	}
	s, id := a.ears, r.PathValue("ear")
	s.mu.Lock()
	l, steers := a.earsOf(r)
	if l == nil || steers || l.ears[id] == nil || !l.rested.IsZero() {
		s.mu.Unlock()
		return nil, errGone
	}
	on, film, file, step, user := l.on, l.item, l.file, l.step, l.user
	s.mu.Unlock()
	if !slices.ContainsFunc(film.Audio, func(t Track) bool { return t.ID == d.Audio }) {
		d.Audio = ""
	}
	answer, play, err := a.hub.StartPlay(r.Context(), on, Want{User: user, ID: film.ID, File: file, Audio: d.Audio, Kbps: earsKbps, Can: []string{"nothing"}, Device: "ears" + id, On: "web", About: url.Values{"name": {"Listen along"}}.Encode()})
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	e := l.ears[id]
	now := &ear{play: play, hub: answer["play"].(string)}
	if s.all[l.key] != l || e == nil || l.step != step { // it ended, or went on to the next one
		a.quiet(now)
		return nil, errGone
	}
	a.quiet(e)
	e.play, e.hub = now.play, now.hub
	return object{"url": answer["url"], "hls": play.HLS, "step": step}, nil
}

// ---------- the way in

// openEars lets phones at home reach this device. On a server they already can. Call without mu.
func (a *App) openEars() error {
	if a.local == nil {
		return nil
	}
	s := a.ears
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.door != nil {
		return nil
	}
	if len(ownIPs()) == 0 {
		return fmt.Errorf("no address at home")
	}
	on, err := net.Listen("tcp4", "0.0.0.0:0")
	if err != nil {
		return err
	}
	s.door = on
	go (&http.Server{Handler: http.HandlerFunc(a.earsDoor), ReadHeaderTimeout: 10 * time.Second}).Serve(on)
	return nil
}

// earsURL is what the code says. On a server it starts from the address that the page knows. Call with mu held.
func (a *App) earsURL(what, key string) string {
	if a.local == nil || a.ears.door == nil {
		return "/" + what + "/" + key
	}
	all := ownIPs()
	ip := all[0]
	if c, err := net.Dial("udp4", "192.0.2.1:9"); err == nil { // the one that leads out of the house, and not to a virtual machine. Sends nothing
		if out := c.LocalAddr().(*net.UDPAddr).IP; slices.ContainsFunc(all, out.Equal) {
			ip = out
		}
		c.Close()
	}
	return fmt.Sprintf("http://%s:%d/%s/%s", ip, a.ears.door.Addr().(*net.TCPAddr).Port, what, key)
}

var earsFiles = []string{"/listen.js", "/style.css", "/lang.txt", "/icon.svg", "/font.woff2"}

// earsDoor lets phones have this page, its sound, and nothing else of Mizly.
func (a *App) earsDoor(w http.ResponseWriter, r *http.Request) {
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	ip, path := net.ParseIP(host), r.URL.Path
	may := strings.HasPrefix(path, "/listen/") || strings.HasPrefix(path, "/remote/") || r.Method == "GET" && (slices.Contains(earsFiles, path) || strings.HasPrefix(path, "/lib/hls-"))
	if key, ok := strings.CutPrefix(path, "/play/"); ok && r.Method == "GET" {
		key, _, _ = strings.Cut(key, "/")
		a.ears.mu.Lock()
		for _, l := range a.ears.all {
			for _, e := range l.ears {
				may = may || e.hub == key && key != ""
			}
		}
		a.ears.mu.Unlock()
	}
	if ip == nil || !onNetwork(ip) || !may || strings.Contains(path, "/../") {
		http.NotFound(w, r)
		return
	}
	r.Header.Del("Cookie")
	a.all.ServeHTTP(w, r)
}

func (a *App) earsRoutes(mux *http.ServeMux) {
	if runtime.GOOS == "js" { // a TV's page can't let anyone in
		return
	}
	a.ears = &listens{all: map[string]*listening{}}
	mux.Handle("POST /api/listen", a.member(a.listen))
	mux.Handle("GET /api/listen/{key}/orders", a.member(a.earOrders))
	for _, what := range []string{"/listen", "/remote"} {
		mux.HandleFunc("GET "+what+"/{key}", func(w http.ResponseWriter, r *http.Request) {
			r.URL.Path = "/listen.html"
			mux.ServeHTTP(w, r)
		})
		mux.Handle("GET "+what+"/{key}/now", handler(func(http.ResponseWriter, *http.Request) (any, error) { return object{"now": earNow()}, nil }))
		mux.HandleFunc("GET "+what+"/{key}/{ear}/where", a.hearWhere)
	}
	mux.Handle("POST /remote/{key}/{ear}/do", handler(a.steer))
	mux.Handle("POST /listen/{key}/{ear}/sound", handler(a.hearSound))
}
