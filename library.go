package main

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

const removedDir = "Removed songs"

// Song is one file in the music folder plus what we know about it.
type Song struct {
	ID      string  `json:"id"`
	File    string  `json:"file"` // path inside the music folder, with forward slashes
	Size    int64   `json:"size"`
	Title   string  `json:"title"`
	Artist  string  `json:"artist"`
	Album   string  `json:"album"`
	Dur     float64 `json:"dur"`
	Added   int64   `json:"added"`
	Fav     bool    `json:"fav"`
	Col     int     `json:"col"`
	CV      int64   `json:"cv"`      // cover version, 0 = no cover
	Scanned bool    `json:"scanned"` // the tags have been read
	Checked bool    `json:"checked"` // compared with the rest of the library
	Prio    int     `json:"prio"`    // how often with shuffle, -2 to 2
	Heard   bool    `json:"heard"`   // searched for silence
	From    float64 `json:"from"`    // the sound starts here, in seconds
	To      float64 `json:"to"`      // the sound stops here, 0 = at the end of the file
	Mute    bool    `json:"mute"`    // no sound at all
}

type List struct {
	ID    string   `json:"id"`
	Name  string   `json:"name"`
	Songs []string `json:"songs"`
}

type Library struct {
	stats map[string]json.RawMessage // listening stats, one entry for each device
	mu    sync.Mutex
	music string
	data  string
	Songs []*Song         `json:"songs"`
	Lists []*List         `json:"lists"`
	Look  json.RawMessage `json:"look,omitempty"` // name, colours and shapes, kept as the page sent them
}

var audioExt = map[string]string{
	".mp3": "audio/mpeg", ".m4a": "audio/mp4", ".mp4": "audio/mp4", ".aac": "audio/aac",
	".wav": "audio/wav", ".flac": "audio/flac", ".ogg": "audio/ogg", ".oga": "audio/ogg",
	".opus": "audio/ogg", ".webm": "audio/webm", ".weba": "audio/webm",
}

var (
	errExists   = errors.New("already in the library")
	errNotFound = errors.New("not found")
	badChars    = regexp.MustCompile(`[<>:"/\\|?*\x00-\x1f]`)
	reserved    = regexp.MustCompile(`(?i)^(con|prn|aux|nul|com\d|lpt\d)$`)
	trackDash   = regexp.MustCompile(`^(?:\d+[\s.\-]+)?(.+?)\s+[-–]\s+(.+)$`)
)

func randomID(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

func openLibrary(music, data string) (*Library, error) {
	l := &Library{music: music, data: data}
	for _, d := range []string{music, filepath.Join(data, "covers")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return nil, err
		}
	}
	b, err := os.ReadFile(l.index())
	if err == nil {
		if err = json.Unmarshal(b, l); err != nil {
			// keep the broken file so nothing is lost, and rebuild from the folder
			os.Rename(l.index(), l.index()+".broken")
			l.Songs, l.Lists = nil, nil
		}
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	if len(l.Songs) > 0 { // a copy from the last start, in case something ever goes wrong
		os.WriteFile(filepath.Join(data, "library-backup.json"), b, 0o644)
	}
	l.stats = map[string]json.RawMessage{}
	if b, err := os.ReadFile(l.statsFile()); err == nil && json.Unmarshal(b, &l.stats) != nil {
		os.Rename(l.statsFile(), l.statsFile()+".broken")
		l.stats = map[string]json.RawMessage{}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return l, l.scan()
}

func (l *Library) index() string { return filepath.Join(l.data, "library.json") }

func (l *Library) statsFile() string { return filepath.Join(l.data, "stats.json") }

var deviceOK = regexp.MustCompile(`^[a-z0-9]{2,40}$`)

func (l *Library) setStats(device string, raw []byte) error {
	var shape struct {
		Songs map[string]json.RawMessage `json:"songs"`
		Days  map[string]float64         `json:"days"`
	}
	if !deviceOK.MatchString(device) || json.Unmarshal(raw, &shape) != nil || shape.Songs == nil || shape.Days == nil {
		return errors.New("bad data")
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, ok := l.stats[device]; !ok && len(l.stats) >= 20 {
		return errors.New("too many devices")
	}
	l.stats[device] = raw
	b, err := json.Marshal(l.stats)
	if err != nil {
		return err
	}
	if err := os.WriteFile(l.statsFile()+".tmp", b, 0o644); err != nil {
		return err
	}
	return os.Rename(l.statsFile()+".tmp", l.statsFile())
}

// save writes to a temporary file first, so a crash cannot leave half a library.
func (l *Library) save() error {
	b, err := json.MarshalIndent(l, "", " ")
	if err != nil {
		return err
	}
	tmp := l.index() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, l.index())
}

func (l *Library) path(s *Song) string { return filepath.Join(l.music, filepath.FromSlash(s.File)) }

func newSong(file string, size int64, col int) *Song {
	base := filepath.Base(file)
	name := strings.TrimSpace(strings.ReplaceAll(strings.TrimSuffix(base, filepath.Ext(base)), "_", " "))
	s := &Song{ID: randomID(8), File: file, Size: size, Title: name, Added: time.Now().UnixMilli(), Col: col % 6}
	if m := trackDash.FindStringSubmatch(name); m != nil {
		s.Artist, s.Title = m[1], m[2]
	}
	return s
}

// scan makes the library match the folder. Call with the lock held.
func (l *Library) scan() error {
	found := map[string]int64{}
	err := filepath.WalkDir(l.music, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err // never treat an unreadable folder as "songs deleted"
		}
		if d.IsDir() {
			if d.Name() == removedDir {
				return filepath.SkipDir
			}
			return nil
		}
		if audioExt[strings.ToLower(filepath.Ext(p))] == "" {
			return nil
		}
		in, err := d.Info()
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(l.music, p)
		found[filepath.ToSlash(rel)] = in.Size()
		return nil
	})
	if err != nil {
		return err
	}
	changed := false
	var keep, gone []*Song
	for _, s := range l.Songs {
		size, ok := found[s.File]
		if !ok {
			gone = append(gone, s)
			continue
		}
		if size != s.Size {
			s.Size, s.Scanned, changed = size, false, true
			s.Heard, s.From, s.To, s.Mute = false, 0, 0, false
		}
		delete(found, s.File)
		keep = append(keep, s)
	}
	names := make([]string, 0, len(found))
	for f := range found {
		names = append(names, f)
	}
	sort.Strings(names)
	for _, f := range names {
		changed = true
		moved := false
		for i, g := range gone { // same size as a missing one: renamed or moved
			if g != nil && g.Size == found[f] {
				g.File, gone[i], moved = f, nil, true
				keep = append(keep, g)
				break
			}
		}
		if !moved {
			keep = append(keep, newSong(f, found[f], len(keep)))
		}
	}
	l.Songs = keep
	for _, g := range gone {
		if g != nil {
			changed = true
			l.forget(g.ID)
		}
	}
	if changed {
		return l.save()
	}
	return nil
}

func (l *Library) find(id string) *Song {
	for _, s := range l.Songs {
		if s.ID == id {
			return s
		}
	}
	return nil
}

func (l *Library) forget(id string) {
	for i, s := range l.Songs {
		if s.ID == id {
			l.Songs = append(l.Songs[:i:i], l.Songs[i+1:]...)
			break
		}
	}
	for _, p := range l.Lists {
		var k []string
		for _, x := range p.Songs {
			if x != id {
				k = append(k, x)
			}
		}
		p.Songs = k
	}
	os.Remove(l.cover(id))
}

func (l *Library) cover(id string) string { return filepath.Join(l.data, "covers", id+".jpg") }

// add stores an uploaded file in the music folder.
func (l *Library) add(name string, body io.Reader) (*Song, error) {
	name = strings.TrimRight(strings.TrimSpace(badChars.ReplaceAllString(name, "_")), ". ")
	ext := filepath.Ext(name)
	stem := strings.TrimSpace(strings.TrimSuffix(name, ext))
	if audioExt[strings.ToLower(ext)] == "" {
		return nil, errors.New("not a music file")
	}
	if r := []rune(stem); len(r) > 150 {
		stem = string(r[:150])
	}
	if stem == "" || reserved.MatchString(stem) {
		stem = "Song " + stem
	}
	tmp, err := os.CreateTemp(l.music, ".adding-*")
	if err != nil {
		return nil, err
	}
	defer os.Remove(tmp.Name())
	size, err := io.Copy(tmp, body)
	if e := tmp.Close(); err == nil {
		err = e
	}
	if err != nil {
		return nil, err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, s := range l.Songs { // the same file under another name
		if s.Size == size && sameFile(l.path(s), tmp.Name()) {
			return s, errExists
		}
	}
	file := stem + ext
	for i := 2; ; i++ {
		_, err := os.Stat(filepath.Join(l.music, file))
		if os.IsNotExist(err) {
			break
		}
		if err != nil {
			return nil, err
		}
		file = stem + " (" + itoa(i) + ")" + ext
	}
	if err := os.Rename(tmp.Name(), filepath.Join(l.music, file)); err != nil {
		return nil, err
	}
	s := newSong(file, size, len(l.Songs))
	l.Songs = append(l.Songs, s)
	return s, l.save()
}

// remove moves the file to "Removed songs" instead of deleting it.
func (l *Library) remove(id string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := l.moveOut(id); err != nil {
		return err
	}
	return l.save()
}

func (l *Library) moveOut(id string) error {
	s := l.find(id)
	if s == nil {
		return errNotFound
	}
	dir := filepath.Join(l.music, removedDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	base := filepath.Base(s.File)
	to := filepath.Join(dir, base)
	for i := 2; ; i++ {
		if _, err := os.Stat(to); os.IsNotExist(err) {
			break
		}
		ext := filepath.Ext(base)
		to = filepath.Join(dir, strings.TrimSuffix(base, ext)+" ("+itoa(i)+")"+ext)
	}
	if err := os.Rename(l.path(s), to); err != nil && !os.IsNotExist(err) {
		return err
	}
	l.forget(id)
	return nil
}

func sameFile(a, b string) bool {
	x, err1 := fileHash(a)
	y, err2 := fileHash(b)
	return err1 == nil && err2 == nil && x == y
}

func fileHash(p string) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	_, err = io.Copy(h, f)
	return string(h.Sum(nil)), err
}

var notWord = regexp.MustCompile(`[^\p{L}\p{N}]+`)

func plain(s string) string {
	return strings.TrimSpace(notWord.ReplaceAllString(strings.ToLower(s), " "))
}

// twins says whether two songs are the same: an identical file, or the same
// title and artist with the same length. Live versions and remixes differ.
func (l *Library) twins(a, b *Song) bool {
	if a.Size == b.Size && sameFile(l.path(a), l.path(b)) {
		return true
	}
	return plain(a.Title) != "" && plain(a.Artist) != "" && plain(a.Title) == plain(b.Title) &&
		plain(a.Artist) == plain(b.Artist) && math.Abs(a.Dur-b.Dur) <= 2
}

// dedupe compares songs that are new since last time with the rest. The oldest
// one stays and takes over the heart and playlists; the extra file is moved to
// "Removed songs". Each song is only checked once.
func (l *Library) dedupe() ([]string, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	gone := []string{}
	all := append([]*Song(nil), l.Songs...)
	sort.SliceStable(all, func(i, j int) bool {
		if all[i].Checked != all[j].Checked {
			return all[i].Checked
		}
		return all[i].Added < all[j].Added
	})
	var kept []*Song
	for _, s := range all {
		if !s.Checked && s.Scanned {
			s.Checked = true
			var twin *Song
			for _, k := range kept {
				if l.twins(k, s) {
					twin = k
					break
				}
			}
			if twin != nil {
				had := map[*List]bool{}
				for _, p := range l.Lists {
					had[p] = slices.Contains(p.Songs, s.ID)
				}
				if err := l.moveOut(s.ID); err == nil {
					twin.Fav = twin.Fav || s.Fav
					for p, in := range had {
						if in && !slices.Contains(p.Songs, twin.ID) {
							p.Songs = append(p.Songs, twin.ID)
						}
					}
					gone = append(gone, s.Title)
					continue
				}
			}
		}
		kept = append(kept, s)
	}
	return gone, l.save()
}
