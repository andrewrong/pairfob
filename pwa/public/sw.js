const CACHE = "pairfob-shell-v9";
const PREF = "pairfob-pref";
const SHELL = ["/", "/pair", "/manifest.webmanifest", "/icon.svg", "/icon-192.png", "/icon-512.png", "/apple-touch-icon.png"];
const SHELL_NETWORK_GRACE_MS = 750;

function shellAssetPaths(html) {
  return [...html.matchAll(/(?:src|href)=["'](\/assets\/[^"'?#]+)["']/g)].map((match) => match[1]);
}

async function precacheShell() {
  const cache = await caches.open(CACHE);
  await cache.addAll(SHELL);
  const assets = new Set();
  for (const path of ["/", "/pair"]) {
    const response = await cache.match(path);
    if (!response) continue;
    const html = await response.text();
    for (const asset of shellAssetPaths(html)) assets.add(asset);
  }
  if (assets.size) await cache.addAll([...assets]);
}

self.addEventListener("install", (event) => {
  event.waitUntil(precacheShell().then(() => self.skipWaiting()));
});

self.addEventListener("activate", (event) => {
  event.waitUntil(
    caches.keys()
      .then((keys) => Promise.all(keys.filter((key) => key !== CACHE).map((key) => caches.delete(key))))
      .then(() => self.clients.claim()),
  );
});

async function cacheSuccessful(request, response) {
  if (response.ok && response.type === "basic") {
    await caches.open(CACHE).then((cache) => cache.put(request, response.clone()));
  }
  return response;
}

async function cacheShellResponse(request, response) {
  if (!response.ok || response.type !== "basic") return;
  const cache = await caches.open(CACHE);
  const assets = shellAssetPaths(await response.clone().text());
  if (assets.length) await cache.addAll(assets);
  await cache.put(request, response);
}

async function cacheFirst(request) {
  const cached = await caches.match(request);
  if (cached) return cached;
  return cacheSuccessful(request, await fetch(request));
}

async function shellNetworkFirst(event, request, fallback) {
  const cached = await caches.match(request) || await caches.match(fallback);
  const network = fetch(request);
  // Cache referenced hashed assets before storing a newer HTML shell, so an
  // offline load never observes a half-updated app version. Only the stored
  // copy waits for them: the page gets the shell as soon as it arrives, or a
  // bundle slower than the grace period would leave it on the old release.
  const stored = network.then((response) => cacheShellResponse(request, response.clone()));
  event.waitUntil(stored.catch(() => undefined));
  if (!cached) return network.catch(() => Response.error());
  let timer;
  const grace = new Promise((resolve) => { timer = setTimeout(() => resolve(null), SHELL_NETWORK_GRACE_MS); });
  const fresh = await Promise.race([network.catch(() => null), grace]);
  clearTimeout(timer);
  if (fresh?.ok) return fresh;
  return cached;
}

self.addEventListener("fetch", (event) => {
  const request = event.request;
  const url = new URL(request.url);
  if (request.method !== "GET" || url.origin !== self.location.origin) return;
  if (url.pathname.startsWith("/api/") || url.pathname.startsWith("/v1/") || url.pathname.startsWith("/v2/")) return;
  // Homepage Docs links to /doc/. Falling back to the cached marketing shell
  // makes that click look like it never left the landing page.
  if (url.pathname === "/doc" || url.pathname.startsWith("/doc/")) return;
  // Release checks must report network failure instead of a cached release.
  if (url.pathname === "/dl/VERSION") return;
  if (request.mode === "navigate") {
    const fallback = url.pathname.startsWith("/pair") ? "/pair" : "/";
    event.respondWith(shellNetworkFirst(event, request, fallback));
    return;
  }
  if (url.pathname.startsWith("/assets/") || SHELL.includes(url.pathname)) {
    event.respondWith(cacheFirst(request).catch(() => Response.error()));
    return;
  }
  event.respondWith(fetch(request).then((response) => cacheSuccessful(request, response)).catch(() => caches.match(request).then((hit) => hit || Response.error())));
});

self.addEventListener("message", (event) => {
  const lang = event.data && event.data.lang;
  if (!event.data || event.data.type !== "pairfob_lang") return;
  if (lang !== "en" && lang !== "zh" && lang !== "auto") return;
  event.waitUntil(caches.open(PREF).then((cache) => cache.put("lang", new Response(lang === "auto" ? "" : lang))));
});
