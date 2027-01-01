package main

import (
	"crypto/subtle"
	"crypto/tls"
	"encoding/json"
	"errors"
	"html/template"
	"io"
	"io/fs"
	"log"
	"mime"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"rsc.io/qr"
)

type server struct {
	lib      *Library
	id       *Identity
	key      string // for the window on this computer, new at every start
	phoneErr string
}

func itoa(i int) string { return strconv.Itoa(i) }

func serve(name string, ln net.Listener, h http.Handler, tc *tls.Config) {
	s := &http.Server{Handler: h, TLSConfig: tc, ReadHeaderTimeout: 10 * time.Second, ErrorLog: log.New(io.Discard, "", 0)}
	var err error
	if tc != nil {
		err = s.ServeTLS(ln, "", "")
	} else {
		err = s.Serve(ln)
	}
	log.Println(name, "stopped:", err)
}

func (s *server) startPhone() {
	setup, err1 := net.Listen("tcp4", ":"+portSetup)
	phone, err2 := net.Listen("tcp4", ":"+portPhone)
	if err := errors.Join(err1, err2); err != nil {
		s.phoneErr = "Another program is using the ports Kassett needs for the phone."
		log.Println(err)
		return
	}
	go serve("setup", setup, s.setupHandler(), nil)
	go serve("phone", phone, s.phoneHandler(), &tls.Config{Certificates: []tls.Certificate{s.id.cert}, MinVersion: tls.VersionTLS12})
	go announce(s.id.Host)
}

func same(a, b string) bool { return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }

// need lets a request through only with the right key.
func need(key string, h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		k := r.Header.Get("X-K")
		if k == "" {
			k = r.URL.Query().Get("k")
		}
		if !same(k, key) {
			http.Error(w, "wrong key", http.StatusForbidden)
			return
		}
		h(w, r)
	}
}

func reply(w http.ResponseWriter, v any, err error) {
	if err != nil {
		code := http.StatusInternalServerError
		if errors.Is(err, errNotFound) {
			code = http.StatusNotFound
		} else if errors.Is(err, errExists) {
			code = http.StatusConflict
		}
		log.Println(err)
		http.Error(w, err.Error(), code)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(v)
}

func (s *server) static(m *http.ServeMux) {
	mime.AddExtensionType(".js", "text/javascript") // Windows can have this wrong
	mime.AddExtensionType(".css", "text/css")
	mime.AddExtensionType(".woff2", "font/woff2")
	mime.AddExtensionType(".webmanifest", "application/manifest+json")
	sub, _ := fs.Sub(webFS, "web")
	files := http.FileServerFS(sub)
	m.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Frame-Options", "DENY")
		files.ServeHTTP(w, r)
	})
	m.HandleFunc("GET /ping", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		io.WriteString(w, "kassett")
	})
}

// reading is what both the computer and the phone may do.
func (s *server) reading(m *http.ServeMux, key string) {
	l := s.lib
	m.HandleFunc("GET /api/library", need(key, func(w http.ResponseWriter, r *http.Request) {
		l.mu.Lock()
		defer l.mu.Unlock()
		err := l.scan()
		songs, lists := l.Songs, l.Lists
		if songs == nil {
			songs = []*Song{}
		}
		if lists == nil {
			lists = []*List{}
		}
		reply(w, map[string]any{"songs": songs, "lists": lists, "name": strings.TrimSuffix(s.id.Host, ".local"), "folder": l.music, "look": l.Look, "stats": l.stats}, err)
	}))
	// The one thing a phone may write: its own listening stats.
	m.HandleFunc("POST /api/stats", need(key, func(w http.ResponseWriter, r *http.Request) {
		device := r.URL.Query().Get("d")
		b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 8<<20))
		if err == nil && (device == "pc") != (key == s.key) {
			err = errors.New("wrong device")
		}
		if err == nil {
			err = l.setStats(device, b)
		}
		reply(w, true, err)
	}))
	m.HandleFunc("GET /api/audio/{id}", need(key, func(w http.ResponseWriter, r *http.Request) {
		l.mu.Lock()
		song := l.find(r.PathValue("id"))
		var p string
		if song != nil {
			p = l.path(song)
		}
		l.mu.Unlock()
		f, err := os.Open(p)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer f.Close()
		w.Header().Set("Content-Type", audioExt[strings.ToLower(filepath.Ext(p))])
		w.Header().Set("Cache-Control", "no-store")
		http.ServeContent(w, r, "", time.Time{}, f)
	}))
	m.HandleFunc("GET /api/cover/{id}", need(key, func(w http.ResponseWriter, r *http.Request) {
		l.mu.Lock()
		song := l.find(r.PathValue("id"))
		l.mu.Unlock()
		if song == nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/jpeg")
		http.ServeFile(w, r, l.cover(song.ID))
	}))
}

func (s *server) localHandler() http.Handler {
	m := http.NewServeMux()
	s.static(m)
	s.reading(m, s.key)
	l := s.lib
	m.HandleFunc("PUT /api/file", need(s.key, func(w http.ResponseWriter, r *http.Request) {
		song, err := l.add(r.URL.Query().Get("name"), r.Body)
		if errors.Is(err, errExists) {
			w.Header().Set("X-Song", song.ID)
		}
		reply(w, song, err)
	}))
	m.HandleFunc("POST /api/song", need(s.key, func(w http.ResponseWriter, r *http.Request) {
		var in Song
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&in); err != nil {
			http.Error(w, "bad data", http.StatusBadRequest)
			return
		}
		l.mu.Lock()
		defer l.mu.Unlock()
		song := l.find(in.ID)
		if song == nil {
			reply(w, nil, errNotFound)
			return
		}
		song.Title, song.Artist, song.Album, song.Dur, song.Fav, song.Scanned, song.Prio = in.Title, in.Artist, in.Album, in.Dur, in.Fav, in.Scanned, max(-2, min(2, in.Prio))
		reply(w, song, l.save())
	}))
	// Where the silence is. Kept apart from /api/song, so it cannot undo an edit made meanwhile.
	m.HandleFunc("POST /api/sound", need(s.key, func(w http.ResponseWriter, r *http.Request) {
		var in Song
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&in); err != nil || in.From < 0 || in.To < 0 {
			http.Error(w, "bad data", http.StatusBadRequest)
			return
		}
		l.mu.Lock()
		defer l.mu.Unlock()
		song := l.find(in.ID)
		if song == nil || song.Size != in.Size { // gone, or the file changed since
			reply(w, nil, errNotFound)
			return
		}
		song.Heard, song.From, song.To, song.Mute = true, in.From, in.To, in.Mute
		reply(w, true, l.save())
	}))
	m.HandleFunc("PUT /api/cover/{id}", need(s.key, func(w http.ResponseWriter, r *http.Request) {
		b, err := io.ReadAll(io.LimitReader(r.Body, 2<<20))
		l.mu.Lock()
		defer l.mu.Unlock()
		song := l.find(r.PathValue("id"))
		if song == nil {
			err = errNotFound
		}
		if err == nil {
			err = os.WriteFile(l.cover(song.ID), b, 0o644)
		}
		if err == nil {
			song.CV = time.Now().UnixMilli()
			err = l.save()
		}
		reply(w, song, err)
	}))
	m.HandleFunc("DELETE /api/song/{id}", need(s.key, func(w http.ResponseWriter, r *http.Request) {
		reply(w, true, l.remove(r.PathValue("id")))
	}))
	m.HandleFunc("POST /api/list", need(s.key, func(w http.ResponseWriter, r *http.Request) {
		var in List
		if err := json.NewDecoder(io.LimitReader(r.Body, 8<<20)).Decode(&in); err != nil || in.ID == "" {
			http.Error(w, "bad data", http.StatusBadRequest)
			return
		}
		if in.Songs == nil {
			in.Songs = []string{}
		}
		l.mu.Lock()
		defer l.mu.Unlock()
		done := false
		for i, p := range l.Lists {
			if p.ID == in.ID {
				l.Lists[i], done = &in, true
			}
		}
		if !done {
			l.Lists = append(l.Lists, &in)
		}
		reply(w, true, l.save())
	}))
	m.HandleFunc("DELETE /api/list/{id}", need(s.key, func(w http.ResponseWriter, r *http.Request) {
		l.mu.Lock()
		defer l.mu.Unlock()
		for i, p := range l.Lists {
			if p.ID == r.PathValue("id") {
				l.Lists = append(l.Lists[:i:i], l.Lists[i+1:]...)
				break
			}
		}
		reply(w, true, l.save())
	}))
	m.HandleFunc("POST /api/look", need(s.key, func(w http.ResponseWriter, r *http.Request) {
		b, err := io.ReadAll(io.LimitReader(r.Body, 64<<10))
		if err != nil || !json.Valid(b) {
			http.Error(w, "bad data", http.StatusBadRequest)
			return
		}
		l.mu.Lock()
		defer l.mu.Unlock()
		l.Look = b
		reply(w, true, l.save())
	}))
	m.HandleFunc("POST /api/dedupe", need(s.key, func(w http.ResponseWriter, r *http.Request) {
		gone, err := l.dedupe()
		reply(w, gone, err)
	}))
	m.HandleFunc("POST /api/folder", need(s.key, func(w http.ResponseWriter, r *http.Request) {
		reply(w, true, openFolder(l.music))
	}))
	m.HandleFunc("GET /api/phone", need(s.key, func(w http.ResponseWriter, r *http.Request) {
		url, bad := "", s.phoneErr
		if ips := lanIPs(); len(ips) > 0 {
			url = "http://" + ips[0].String() + ":" + portSetup + "/"
		} else if bad == "" {
			bad = "This computer is not on a home network right now."
		}
		reply(w, map[string]string{"url": url, "error": bad}, nil)
	}))
	m.HandleFunc("GET /api/qr", need(s.key, func(w http.ResponseWriter, r *http.Request) {
		ips := lanIPs()
		if len(ips) == 0 {
			http.NotFound(w, r)
			return
		}
		// the part after # is the pairing key; browsers never send it over the network
		c, err := qr.Encode("http://"+ips[0].String()+":"+portSetup+"/#"+s.id.PhoneKey, qr.M)
		if err != nil {
			http.Error(w, "no code", 500)
			return
		}
		c.Scale = 8
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "no-store")
		w.Write(c.PNG())
	}))
	// Only answer to our own address, so no website can reach in through a trick name.
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != "127.0.0.1:"+portLocal {
			http.Error(w, "wrong address", http.StatusForbidden)
			return
		}
		m.ServeHTTP(w, r)
	})
}

func (s *server) phoneHandler() http.Handler {
	m := http.NewServeMux()
	s.static(m)
	s.reading(m, s.id.PhoneKey)
	// The start address carries the key, because iPhones give a home screen app
	// its own empty storage, separate from Safari's.
	m.HandleFunc("GET /app.webmanifest", need(s.id.PhoneKey, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/manifest+json")
		w.Header().Set("Cache-Control", "no-store")
		json.NewEncoder(w).Encode(map[string]any{
			"name": "Kassett", "short_name": "Kassett", "id": "/", "scope": "/", "start_url": "/?k=" + s.id.PhoneKey,
			"display": "standalone", "background_color": "#ffc933", "theme_color": "#ffc933",
			"icons": []map[string]string{{"src": "/icon-512.png", "sizes": "512x512", "type": "image/png"}},
		})
	}))
	return m
}

func (s *server) setupHandler() http.Handler {
	m := http.NewServeMux()
	t := template.Must(template.ParseFS(webFS, "web/setup.html"))
	m.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		t.Execute(w, map[string]string{"Host": s.id.Host, "Port": portPhone, "Name": "Kassett music on " + strings.TrimSuffix(s.id.Host, ".local")})
	})
	m.HandleFunc("GET /kassett.crt", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/x-x509-ca-cert")
		w.Write(s.id.Root)
	})
	for _, f := range []string{"icon-512.png", "fonts.css", "f400.woff2", "f500.woff2", "f700.woff2", "k400.woff2", "k700.woff2"} {
		m.HandleFunc("GET /"+f, func(w http.ResponseWriter, r *http.Request) { http.ServeFileFS(w, r, webFS, "web/"+f) })
	}
	return m
}
