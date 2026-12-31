/* Reads title, artist, album and cover from MP3 (ID3v2), FLAC and M4A/MP4 files.
   readTags(file) resolves {title, artist, album, pic} with whatever it finds. */
async function readTags(file) {
  const bytes = async (from, to) => new Uint8Array(await file.slice(from, to).arrayBuffer());
  const latin = b => new TextDecoder('windows-1252').decode(b);
  const utf8 = b => new TextDecoder().decode(b);
  const u32 = (b, i) => ((b[i] << 24) | (b[i + 1] << 16) | (b[i + 2] << 8) | b[i + 3]) >>> 0;
  const synch = (b, i) => (b[i] << 21) | (b[i + 1] << 14) | (b[i + 2] << 7) | b[i + 3];
  const out = {};
  const head = await bytes(0, 12);

  if (latin(head.slice(0, 3)) === 'ID3') {
    const ver = head[3];
    let d = await bytes(10, 10 + synch(head, 6));
    const unsync = b => {
      const r = new Uint8Array(b.length);
      let n = 0;
      for (let i = 0; i < b.length; i++) {
        r[n++] = b[i];
        if (b[i] === 255 && b[i + 1] === 0) i++;
      }
      return r.slice(0, n);
    };
    if (head[5] & 128 && ver < 4) d = unsync(d);
    let p = 0;
    if (head[5] & 64) p = ver === 4 ? synch(d, 0) : u32(d, 0) + 4;
    const old = ver === 2, hl = old ? 6 : 10;
    const text = (enc, b) => {
      const s = enc === 0 ? latin(b)
        : enc === 3 ? utf8(b)
        : enc === 2 ? new TextDecoder('utf-16be').decode(b)
        : new TextDecoder(b[0] === 254 && b[1] === 255 ? 'utf-16be' : 'utf-16le').decode(b);
      return s.replace(/^\uFEFF/, '');
    };
    while (p + hl < d.length && d[p]) {
      const id = latin(d.slice(p, p + (old ? 3 : 4)));
      const size = old ? (d[p + 3] << 16) | (d[p + 4] << 8) | d[p + 5] : ver === 4 ? synch(d, p + 4) : u32(d, p + 4);
      const flags = old ? 0 : d[p + 9];
      let f = d.slice(p + hl, p + hl + size);
      p += hl + size;
      if (!size) continue;
      if (ver === 4) {
        if (flags & 1) f = f.slice(4);
        if (flags & 2) f = unsync(f);
      }
      const key = { TIT2: 'title', TT2: 'title', TPE1: 'artist', TP1: 'artist', TALB: 'album', TAL: 'album' }[id];
      if (key) out[key] = text(f[0], f.slice(1)).split('\0').filter(Boolean).join(', ').trim();
      if ((id === 'APIC' || id === 'PIC') && !out.pic) {
        const enc = f[0];
        let q = 1, mime = 'image/jpeg';
        if (old) q = 4;
        else {
          while (q < f.length && f[q]) q++;
          mime = latin(f.slice(1, q)) || mime;
          q++;
        }
        q++; // picture type
        if (enc === 1 || enc === 2) {
          while (q < f.length && (f[q] || f[q + 1])) q += 2;
          q += 2;
        } else {
          while (q < f.length && f[q]) q++;
          q++;
        }
        out.pic = new Blob([f.slice(q)], { type: mime });
      }
    }
    return out;
  }

  if (latin(head.slice(0, 4)) === 'fLaC') {
    let p = 4;
    for (let last = false; !last && p < file.size;) {
      const h = await bytes(p, p + 4);
      last = !!(h[0] & 128);
      const type = h[0] & 127, size = (h[1] << 16) | (h[2] << 8) | h[3];
      if (type === 4) {
        const b = await bytes(p + 4, p + 4 + size), v = new DataView(b.buffer);
        let q = 4 + v.getUint32(0, true), n = v.getUint32(q, true);
        q += 4;
        while (n-- > 0) {
          const l = v.getUint32(q, true), s = utf8(b.slice(q + 4, q + 4 + l)), e = s.indexOf('=');
          q += 4 + l;
          const k = s.slice(0, e).toLowerCase();
          if (['title', 'artist', 'album'].includes(k)) out[k] = out[k] ? out[k] + ', ' + s.slice(e + 1) : s.slice(e + 1);
        }
      }
      if (type === 6 && !out.pic) {
        const b = await bytes(p + 4, p + 4 + size);
        const ml = u32(b, 4), mime = latin(b.slice(8, 8 + ml)), dl = u32(b, 8 + ml);
        out.pic = new Blob([b.slice(32 + ml + dl)], { type: mime });
      }
      p += 4 + size;
    }
    return out;
  }

  if (latin(head.slice(4, 8)) === 'ftyp') {
    // find the moov box, then moov > udta > meta > ilst
    let p = 0, moov = null;
    while (p + 8 <= file.size) {
      const h = await bytes(p, p + 16);
      let size = u32(h, 0);
      if (size === 1) size = u32(h, 8) * 2 ** 32 + u32(h, 12);
      if (!size) size = file.size - p;
      if (size < 8) break;
      if (latin(h.slice(4, 8)) === 'moov') { moov = await bytes(p + 8, p + size); break; }
      p += size;
    }
    const kids = b => {
      const r = [];
      for (let i = 0; i + 8 <= b.length;) {
        const size = u32(b, i);
        if (size < 8) break;
        r.push([latin(b.slice(i + 4, i + 8)), b.subarray(i + 8, i + size)]);
        i += size;
      }
      return r;
    };
    const find = (b, name) => b && kids(b).find(k => k[0] === name)?.[1];
    const meta = find(find(moov, 'udta'), 'meta');
    for (const [name, box] of kids(find(meta?.subarray(4), 'ilst') || new Uint8Array())) {
      const data = find(box, 'data');
      if (!data) continue;
      const key = { '©nam': 'title', '©ART': 'artist', '©alb': 'album' }[name];
      if (key) out[key] = utf8(data.slice(8));
      if (name === 'covr') out.pic = new Blob([data.slice(8)], { type: data[8] === 137 ? 'image/png' : 'image/jpeg' });
    }
  }
  return out;
}
