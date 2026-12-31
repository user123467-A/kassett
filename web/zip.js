/* Lists what is inside a zip without loading it all into memory.
   readZip(file) resolves [{name, size, locked, file()}]; file() unpacks that one entry. */
async function readZip(zip) {
  const view = async (from, to) => new DataView(await zip.slice(from, to).arrayBuffer());
  const big = (v, i) => Number(v.getBigUint64(i, true));
  const start = Math.max(0, zip.size - 65557), tail = await view(start, zip.size);
  let e = tail.byteLength - 22;
  while (e >= 0 && tail.getUint32(e, true) !== 0x06054b50) e--;
  if (e < 0) throw new Error('not a zip');
  let count = tail.getUint16(e + 10, true), size = tail.getUint32(e + 12, true), at = tail.getUint32(e + 16, true);
  if (e >= 20 && tail.getUint32(e - 20, true) === 0x07064b50) { // zip64, for very big files
    const p = big(tail, e - 12), v = await view(p, p + 56);
    if (v.getUint32(0, true) === 0x06064b50) { count = big(v, 32); size = big(v, 40); at = big(v, 48); }
  }
  const d = await view(at, at + size), out = [];
  for (let p = 0, n = 0; n < count && p + 46 <= d.byteLength; n++) {
    if (d.getUint32(p, true) !== 0x02014b50) break;
    const flags = d.getUint16(p + 8, true), method = d.getUint16(p + 10, true);
    let packed = d.getUint32(p + 20, true), full = d.getUint32(p + 24, true), pos = d.getUint32(p + 42, true);
    const nl = d.getUint16(p + 28, true), xl = d.getUint16(p + 30, true), cl = d.getUint16(p + 32, true);
    const raw = new Uint8Array(d.buffer, p + 46, nl);
    let name;
    try { name = new TextDecoder('utf-8', { fatal: true }).decode(raw); }
    catch { name = new TextDecoder('windows-1252').decode(raw); }
    for (let x = p + 46 + nl, end = x + xl; x + 4 <= end;) {
      const id = d.getUint16(x, true), len = d.getUint16(x + 2, true);
      if (id === 1) {
        let q = x + 4;
        if (full === 0xffffffff) { full = big(d, q); q += 8; }
        if (packed === 0xffffffff) { packed = big(d, q); q += 8; }
        if (pos === 0xffffffff) pos = big(d, q);
      }
      x += 4 + len;
    }
    p += 46 + nl + xl + cl;
    const base = name.split(/[\\/]/).pop();
    if (!base || base.startsWith('._') || name.startsWith('__MACOSX/')) continue;
    out.push({
      path: name, name: base, size: full, locked: !!(flags & 1),
      file: async () => {
        const h = await view(pos, pos + 30);
        if (h.getUint32(0, true) !== 0x04034b50) throw new Error('broken zip');
        const from = pos + 30 + h.getUint16(26, true) + h.getUint16(28, true), part = zip.slice(from, from + packed);
        let blob;
        if (method === 0) blob = part;
        else if (method === 8) {
          // stop as soon as it grows past the size the zip promised
          let got = 0;
          const cap = new TransformStream({ transform(c, t) { got += c.byteLength; if (got > full) throw new Error('broken zip'); t.enqueue(c); } });
          blob = await new Response(part.stream().pipeThrough(new DecompressionStream('deflate-raw')).pipeThrough(cap)).blob();
        } else throw new Error('unknown packing');
        if (blob.size !== full) throw new Error('broken zip');
        return new File([blob], base);
      },
    });
  }
  return out;
}
