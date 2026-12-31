// Keeps the app itself on the phone, so it opens with the computer off.
const NAME = 'kassett-app-2';
const FILES = ['/', '/tags.js', '/zip.js', '/fonts.css', '/f400.woff2', '/f500.woff2', '/f700.woff2', '/k400.woff2', '/k700.woff2', '/icon-512.png'];
self.addEventListener('install', e => e.waitUntil(caches.open(NAME).then(c => c.addAll(FILES)).then(() => self.skipWaiting())));
self.addEventListener('activate', e => e.waitUntil(self.clients.claim()));
self.addEventListener('fetch', e => {
  const u = new URL(e.request.url);
  if (e.request.method !== 'GET' || !FILES.includes(u.pathname)) return; // songs and lists go straight to the computer
  const fresh = fetch(u.pathname, { cache: 'no-cache' }).then(async r => {
    if (r.ok) await (await caches.open(NAME)).put(u.pathname, r.clone());
    return r;
  });
  e.waitUntil(fresh.catch(() => {}));
  e.respondWith(caches.match(u.pathname).then(hit => hit || fresh));
});
