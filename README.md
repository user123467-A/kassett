# Kassett

A small music player for your own files. The computer keeps the library in a normal folder, and an iPhone on the same Wi-Fi can copy the songs and play them offline. No account and no subscription.

## What it does

- Plays MP3, M4A, WAV, FLAC and OGG
- Adds songs from files, folders and zip files (a zip becomes its own playlist)
- Skips duplicates
- Skips silence at the start and end of songs, and songs without any sound (the files are not changed)
- Playlists, favourites, search, shuffle and repeat
- Shuffle that learns from what you skip and search for, and a "how often" setting for each song
- Listening stats
- Your own name, colours, line thickness and roundness

## Install

**Windows 10 or 11**

1. Download `Kassett.exe` from the [latest release](https://github.com/user123467-A/kassett/releases/latest).
2. Open it. There is nothing to install. Windows may warn about an unknown publisher, because the app is not signed. Press **More info**, then **Run anyway**.
3. Drop in your music, or put files in the `Kassett` folder inside your Music folder.

To update, close Kassett and replace the file with the new one. Your music and playlists are kept somewhere else and are not touched.

**iPhone (optional)**

1. Connect the phone to the same Wi-Fi as the computer.
2. Press **Phone** in Kassett. If Windows asks, allow private networks.
3. Scan the code with the camera, open it in **Safari**, and follow the steps there. You install a certificate that only covers your own computer, and then add Kassett to your home screen.
4. Open Kassett from the new icon and keep it open while the songs copy.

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

## Build it yourself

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

## License

[MIT](LICENSE)
