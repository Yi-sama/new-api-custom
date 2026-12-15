self.addEventListener("install", event => event.waitUntil(self.skipWaiting()));
self.addEventListener("activate", event => event.waitUntil(self.clients.claim()));
self.addEventListener("fetch", event => {
  const url = new URL(event.request.url);
  const match = /^\/video-canvas\/stream\/(studio_[a-f0-9]{32})\.mp4$/.exec(url.pathname);
  if (url.origin !== self.location.origin || !match || event.request.method !== "GET") return;
  event.respondWith(stream(event, match[1]));
});
async function stream(event, id) {
  const page = await self.clients.get(event.clientId);
  if (!page || new URL(page.url).origin !== self.location.origin) return new Response(null,{status:403});
  const channel = new MessageChannel();
  const token = await new Promise(resolve => {
    const finish = value => {clearTimeout(timer);channel.port1.close();resolve(value)};
    const timer = setTimeout(()=>finish(null),15000);
    channel.port1.onmessage = e => finish(e.data);
    page.postMessage({kind:"canvas-video-play-session"},[channel.port2]);
  });
  if (typeof token !== "string" || !token) return new Response(null,{status:401});
  const headers = new Headers({Authorization:"Bearer "+token});
  const range = event.request.headers.get("range");
  if (range) headers.set("Range",range);
  return fetch("/api/video-studio/jobs/"+id+"/result",{headers,cache:"no-store",credentials:"omit",redirect:"error",signal:event.request.signal});
}
