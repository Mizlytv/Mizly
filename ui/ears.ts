// A phone beside this player. It scans a code and needs no app: with one it plays the film's sound in step, with the other it's the remote. The phone's page is listen.ts.
type Ears = {key: string, url: string, steer: string, people: number, remotes: number, off: number, trip: number}
type EarsAnswer = {over?: boolean, now: number} & Omit<Ears, "off" | "trip">
let mayListen = false, ears: Ears | null = null, earsBusy = false, earsAgain = false, earsSay: (() => void) | null = null, waiting_ = false   // waiting_: nothing plays, but a remote waits for the next film
// A room or a group changes the speed a little all the time.
const inStep = () => !!room || !!together_
/** Where the film is, at a moment on Mizly's clock. `open` starts it. */
async function tellEars(open?: boolean) {
  const plays = !!watching && !box.hidden
  if (plays) waiting_ = false
  if (!plays && !waiting_ || !ears && !open) return
  if (earsBusy) { earsAgain = true; return }
  earsBusy = true
  const had = ears, sent = performance.now()
  try {
    const d = await api<EarsAnswer>("/api/listen", waiting_ ? {key: had!.key, idle: true} : {key: had?.key ?? "", server: watching!.source.server, id: watching!.source.id, file: watching!.source.file, at: whereNow(), when: had ? sent + had.off : 0,
      paused: !play || video.paused || video.seeking || video.readyState < 3, rate: inStep() ? speed : video.playbackRate,
      length: Number.isFinite(video.duration) ? video.duration : watching!.item.length, volume: video.muted ? 0 : video.volume, audio: heardNow()?.id ?? "", sub: readNow()?.id ?? "", back: skipsBack(), ahead: skipsAhead()})
    const got = performance.now(), trip = got - sent
    if (had !== ears) return
    if (d.over) ears = null
    else {
      const better = !had || trip < had.trip * 1.3   // the fastest way there and back says best how far the clocks are apart
      ears = {...d, url: new URL(d.url, location.origin).href, steer: new URL(d.steer, location.origin).href, off: better ? d.now - (sent + got) / 2 : had.off, trip: better ? trip : had.trip * 1.05}
      if (!had) { earsAgain = true; void hearRemotes(d.key) }   // now with the right clock
    }
    earsSay?.()
  } catch (e) { if (open) throw e } finally {
    earsBusy = false
    if (earsAgain) { earsAgain = false; void tellEars() }
  }
}
function endEars() {
  if (!ears) return
  const {key} = ears; ears = null; waiting_ = false; earsSay?.()
  api("/api/listen", {key, over: true}).catch(() => {})
}
/** The film is over. A remote goes on waiting for the next one, so nobody has to scan again. */
function restEars() { if (ears?.remotes) { waiting_ = true; void tellEars() } else endEars() }
/** Does what a remote says. */
async function hearRemotes(key: string) {
  while (ears?.key === key) {
    try {
      const answer = await fetch(`/api/listen/${key}/orders`)
      if (!answer.ok) return
      const lines = answer.body!.pipeThrough(new TextDecoderStream()).getReader()
      for (let text = ""; ears?.key === key;) {
        const {done, value} = await lines.read()
        if (done) break
        text += value
        const whole = text.split("\n"); text = whole.pop()!
        for (const one of whole) if (one) { const order = JSON.parse(one); if (order.do) { usedAt = performance.now(); obey(order as Order).catch(e => toast(reason(e))) } }
      }
      void lines.cancel().catch(() => {})
    } catch {}
    await new Promise(ok => setTimeout(ok, 1000))
  }
}
for (const e of ["play", "pause", "playing", "waiting", "seeking", "seeked", "ratechange", "volumechange"]) video.addEventListener(e, () => { if (ears && !(inStep() && e === "ratechange")) void tellEars() })
setInterval(() => void tellEars(), 3000)
async function earsMenu(steers: boolean) {
  try { if (!ears) await tellEars(true) } catch (e) { return toast(reason(e)) }
  if (!ears || !watching) return
  const many = el("p", {role: "status"}), home = alone() ? "Scan this with a phone on the same Wi-Fi." : "Scan this with a phone."
  const menu = paper(steers ? "Use a phone as a remote" : "Listen on a phone", qrCode(steers ? ears.steer : ears.url), el("p", {}, home), el("p", {}, steers ? "You don't need an app." : "It only plays the audio."),
    many, el("button", {type: "button", onclick: () => { endEars(); menu.close() }}, "Stop"))
  earsSay = () => {
    if (!ears) return menu.close()
    many.textContent = steers ? ears.remotes ? plural(ears.remotes, "phone is connected", "phones are connected") : "No phone is connected yet" : ears.people ? plural(ears.people, "phone is listening", "phones are listening") : "No phone is listening yet"
  }
  earsSay(); menu.classList.add("pop", "scanning"); box.append(menu); menu.show(); menu.addEventListener("close", () => { earsSay = null; wake() }); wake()
  menu.querySelector<HTMLElement>(":scope>button")!.focus()
}
