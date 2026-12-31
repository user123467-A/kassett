// Kassett: a small music player for your own files.
// The computer keeps the library in a normal folder. A phone on the same Wi-Fi
// can connect to it and copy the songs, so they play offline.
package main

import (
	"embed"
	"flag"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

//go:embed web
var webFS embed.FS

const (
	portSetup = "47800" // phone setup page, plain http
	portPhone = "47801" // phone app, https
	portLocal = "47802" // this computer only
)

func main() {
	home, _ := os.UserHomeDir()
	conf, err := os.UserConfigDir()
	if err != nil {
		conf = home
	}
	music := flag.String("music", filepath.Join(home, "Music", "Kassett"), "folder with the songs")
	data := flag.String("data", filepath.Join(conf, "Kassett"), "folder for settings")
	headless := flag.Bool("headless", false, "run without a window")
	flag.Parse()

	if err := os.MkdirAll(*data, 0o700); err != nil {
		fatal("Kassett could not make its settings folder.\n" + err.Error())
	}
	if f, err := os.OpenFile(filepath.Join(*data, "log.txt"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600); err == nil && !*headless {
		log.SetOutput(f)
	}

	ln, err := net.Listen("tcp", "127.0.0.1:"+portLocal)
	if err != nil {
		if alreadyRunning() {
			focusExisting()
			return
		}
		fatal("Kassett could not start, because another program is using port " + portLocal + ".")
	}
	lib, err := openLibrary(*music, *data)
	if err != nil {
		fatal("Kassett could not open the music folder.\n" + err.Error())
	}
	id, err := loadIdentity(*data)
	if err != nil {
		fatal("Kassett could not prepare the phone connection.\n" + err.Error())
	}
	s := &server{lib: lib, id: id, key: randomID(24)}
	go serve("local", ln, s.localHandler(), nil)
	s.startPhone()

	url := "http://127.0.0.1:" + portLocal + "/?k=" + s.key
	if *headless {
		log.Println("open", url)
		log.Println("phone key", id.PhoneKey)
		select {}
	}
	openWindow(url, *data)
}

func alreadyRunning() bool {
	c := http.Client{Timeout: 2 * time.Second}
	r, err := c.Get("http://127.0.0.1:" + portLocal + "/ping")
	if err != nil {
		return false
	}
	defer r.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(r.Body, 20))
	return string(b) == "kassett"
}
