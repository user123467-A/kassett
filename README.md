# Kassett

A small music player for your own files. The computer keeps the library in a normal folder, and an iPhone on the same Wi-Fi can copy the songs and play them offline. No account and no subscription.

## What it does

- Plays MP3, M4A, WAV, FLAC and OGG
- Adds songs from files, folders and zip files (a zip becomes its own playlist)
- Skips duplicates
- Playlists, favourites, search, shuffle and repeat
- Shuffle that learns from what you skip and search for, and a "how often" setting for each song
- Listening stats
- Your own name, colours, line thickness and roundness

## How it works

- **Windows app:** a Go program that shows `web/index.html` in a WebView2 window. Songs are saved in `Music\Kassett`, settings and stats in `%APPDATA%\Kassett`.
- **Phone app:** the same page as a home screen web app. Songs are saved on the phone, so it works without internet.
- **Connection:** iPhones only allow offline web apps over https, so each computer makes its own certificate the first time it starts. The key that signed it is thrown away right after. Pairing is done with a QR code.

| File | What it is |
|---|---|
| `main.go`, `window_windows.go` | Start and window |
| `library.go` | Songs, playlists, duplicates, stats |
| `server.go` | Local server for the window and the phone |
| `identity.go`, `mdns.go` | Certificate, and how the phone finds the computer |
| `web/` | The player, the phone setup page and the offline part |

## Build

Needs [Go](https://go.dev/dl/). All Go libraries are in `vendor/`.

On Windows (PowerShell):

```
go build -trimpath -ldflags "-s -w -H windowsgui" -o Kassett-raw.exe .
```

That file already works. To add the icon and version info (needs Node), run this to get `Kassett.exe`:

```
cd tools
npm install
node icon.mjs
```

## Libraries and fonts

go-webview2, go-winloader, rsc.io/qr, golang.org/x/sys, golang.org/x/net (`dnsmessage`), and the fonts Familjen Grotesk and Kalam. Their licences are in `vendor/`, `dnsmessage/` and `licenses/`.
