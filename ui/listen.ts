// The page a phone opens to listen along. It stands alone, without the rest of Mizly, and is in a block because all files share their names.
// The film plays somewhere else. That player says where it is, and this page keeps its sound in step. Opened as /remote/ it steers that player instead.
{
  type Track_ = {id: string, label: string, lang: string, default: boolean}
  type Where = {title: string, step: number, at: number, when: number, now: number, paused: boolean, rate: number, tracks: Track_[], over?: boolean, idle?: boolean, subs: Track_[], length: number, volume: number, audio: string, sub: string, back: number, ahead: number}
  const at = document.querySelector("#listening .gate")!, [, what, key] = location.pathname.split("/"), sound = new Audio()
  const keep = (name: string, to?: string) => { try { if (to !== undefined) localStorage.setItem(name, to); return localStorage.getItem(name) ?? "" } catch { return "" } }
  const me = Array.from(crypto.getRandomValues(new Uint32Array(3)), n => n.toString(36)).join("-"), steers = what === "remote", here = `/${what}/${key}/`
  // ---------- words
  const words = new Map<string, string>(), say = (text: string, n?: number) => (words.get(text) ?? text).replace("{}", String(n))
  const learnWords = async () => {
    const lines = (await (await fetch("/lang.txt?to=" + navigator.language.slice(0, 2))).text()).split("\n").filter(l => l && !l.startsWith("#")), n = lines[0].split("|").indexOf(navigator.language.slice(0, 2))
    if (n > 0) { document.documentElement.lang = navigator.language.slice(0, 2); for (const l of lines) { const all = l.split("|"); if (all[n]) words.set(all[0], all[n]) } }
  }
  const make = <K extends keyof HTMLElementTagNameMap>(tag: K, with_: object = {}, ...kids: (Node | string)[]) => { const n = Object.assign(document.createElement(tag), with_); n.append(...kids); return n }
  const only = (title: string, text: string) => at.replaceChildren(make("h1", {}, say(title)), make("p", {}, say(text)))
  // ---------- one clock: the fastest of the last few round trips says best how far this phone's is from Mizly's
  const clocks: {trip: number, off: number}[] = []
  const learnClock = async () => {
    const sent = performance.now(), {now} = await (await fetch(here + "now", {cache: "no-store"})).json() as {now: number}, got = performance.now()
    clocks.push({trip: got - sent, off: now - (sent + got) / 2}); if (clocks.length > 12) clocks.shift()
  }
  const theirNow = () => performance.now() + clocks.reduce((a, b) => b.trip < a.trip ? b : a).off

  let is: Where | null = null, hls: Hls | null = null, step = -1, track = "", wants = false, late = Number(keep("listenLate")) || 0   // late: how much later than the film the sound should come, in ms
  let leapt = -1e9, cost = .15, leaping = 0   // cost: about how long a jump takes, so the next one lands further on
  const place = () => is!.at + (is!.paused ? 0 : Math.max(0, theirNow() - is!.when) / 1000 * is!.rate) - late / 1000
  const gap = () => place() - sound.currentTime
  // ---------- following
  function follow() {
    if (!is || !clocks.length || !wants || step !== is.step || sound.readyState < 1) return
    const off = gap()
    if (is.paused) {
      if (!sound.paused) sound.pause()
      if (Math.abs(off) > .1 && !sound.seeking) sound.currentTime = Math.max(0, place())
      return
    }
    if (sound.paused) { sound.play().catch((e: Error) => { if (e.name === "NotAllowedError") { wants = false; draw() } }); return }   // any other reason passes: it's still loading
    if (sound.seeking || sound.readyState < 3) return
    if (leaping) { cost = Math.min(1.5, Math.max(0, cost + gap() * .7)); leaping = 0 }   // what was still missing after the last jump
    // Small gaps close by a slightly different speed, which nobody hears. Big ones need a jump, but not one after another.
    if (Math.abs(off) > .6 && performance.now() - leapt > 2500) { leapt = leaping = performance.now(); sound.currentTime = Math.max(0, place() + cost); return }
    const speed = is.rate * (Math.abs(off) < .02 ? 1 : 1 + Math.sign(off) * Math.min(.06, Math.max(.005, Math.abs(off) / 4)))
    if (Math.abs(sound.playbackRate - speed) > .002) sound.playbackRate = speed
  }
  // ---------- the sound
  const fits = (t: Track_) => { try { return new Intl.Locale(t.lang).language === (keep("listenLang") || navigator.language.slice(0, 2)) } catch { return false } }
  async function load() {
    const mine = step = is!.step
    if (!is!.tracks.some(t => t.id === track)) track = (is!.tracks.find(fits) ?? is!.tracks.find(t => t.default) ?? is!.tracks[0])?.id ?? ""
    const r = await fetch(here + me + "/sound", {method: "POST", headers: {"Content-Type": "application/json"}, body: JSON.stringify({audio: track})}), d = await r.json() as {url: string, hls: boolean, error?: string}
    if (mine !== step) return
    if (!r.ok) throw Error(d.error)
    hls?.destroy(); hls = null
    const own = /iPhone|iPad|Macintosh/.test(navigator.userAgent) && !/Chrom/.test(navigator.userAgent)   // Safari goes on with the screen off only when it plays by itself
    if (d.hls && !own && window.Hls?.isSupported()) {
      hls = new Hls({startPosition: Math.max(0, place()), maxBufferLength: 30, backBufferLength: 20})
      const one = hls
      one.on(Hls.Events.ERROR, (_, e) => { if (e.fatal) setTimeout(() => { if (one === hls && mine === step) load().catch(fail) }, 2000) })
      hls.loadSource(d.url); hls.attachMedia(sound)
    } else sound.src = d.url
    draw()
  }
  const fail = (e: unknown) => { const mine = step; setTimeout(() => { if (is && step === mine) load().catch(fail) }, 5000); note.textContent = e instanceof Error && e.message ? say(e.message) : say("The audio couldn't be loaded") }
  sound.preload = "auto"; (sound as HTMLMediaElement & {preservesPitch: boolean}).preservesPitch = true
  for (const e of ["canplay", "seeked", "playing", "loadedmetadata"]) sound.addEventListener(e, follow)
  setInterval(follow, 250); setInterval(() => void learnClock().catch(() => {}), 5000)
  // ---------- the remote
  const ICON = {play: "M8 5.2v13.6a.8.8 0 0 0 1.2.7l11-6.8a.8.8 0 0 0 0-1.4l-11-6.8A.8.8 0 0 0 8 5.2z", pause: "M8 5v14M16 5v14", rewind: "M4 12a8 8 0 1 0 2.5-5.8M4 4v4.5h4.5", forward: "M20 12a8 8 0 1 1-2.5-5.8M20 4v4.5h-4.5", sound: "M4 9.5v5h3.5L12 18.5v-13L7.5 9.5zM16 9a4.5 4.5 0 0 1 0 6M18.8 6.5a8 8 0 0 1 0 11"}
  function sign(name: keyof typeof ICON, n?: number) {
    const part = (tag: string, to: object, text = "") => { const x = document.createElementNS("http://www.w3.org/2000/svg", tag); for (const [k, v] of Object.entries(to)) x.setAttribute(k, v); x.textContent = text; return x }
    const svg = part("svg", {viewBox: "0 0 24 24", "aria-hidden": "true", ...(name === "play" && {class: "solid"})})
    svg.append(part("path", {d: ICON[name]}), ...(n ? [part("text", {x: "12", y: "14.9", "text-anchor": "middle", "font-size": "7.6", "font-weight": "700", fill: "currentColor", stroke: "none"}, String(n))] : []))
    return svg
  }
  const clock = (s: number) => { const t = Math.max(0, Math.floor(s)), two = (n: number) => String(n).padStart(2, "0"); return t >= 3600 ? `${Math.floor(t / 3600)}:${two(Math.floor(t / 60) % 60)}:${two(t % 60)}` : `${Math.floor(t / 60)}:${two(t % 60)}` }
  const order = (what: string, more = {}) => { fetch(here + me + "/do", {method: "POST", headers: {"Content-Type": "application/json"}, body: JSON.stringify({do: what, ...more})}).catch(() => {}) }
  let tick = () => {}
  const inside = (to: number) => Math.max(0, Math.min(is!.length || 1e6, to))
  /** Until the player says so itself, this shows what was just asked for. */
  const leap = (to: number) => { is!.at = inside(to); is!.when = theirNow(); order("seek", {at: is!.at}); tick() }
  function dressRemote() {
    const d = is!
    let dragging = false
    const line = make("input", {type: "range", min: "0", max: String(Math.max(1, d.length)), step: "1", ariaLabel: say("Position"), oninput: () => { dragging = true; tick() }, onchange: () => { dragging = false; leap(+line.value) }})
    const loud = make("input", {type: "range", min: "0", max: "1", step: ".02", ariaLabel: say("Volume"), onchange: () => { is!.volume = +loud.value; order("volume", {to: +loud.value}); loud.blur() }})
    const gone = make("span"), left = make("span"), main = make("button", {type: "button", className: "round main big", onclick: () => { const still = is!.paused, now = inside(place()); order(still ? "play" : "pause", {at: now}); Object.assign(is!, {at: now, when: theirNow(), paused: !still}); tick() }})
    const skip = (by: number, text: string) => make("button", {type: "button", className: "round", ariaLabel: say(text, Math.abs(by)), onclick: () => leap(inside(place()) + by)}, sign(by < 0 ? "rewind" : "forward", Math.abs(by)))
    const pick = (title: string, all: Track_[], now: () => string, ask: (id: string) => void) => { const c = make("select", {className: "set", onchange: () => ask(c.value)}, ...all.map(t => { const o = make("option", {value: t.id}, t.id ? t.label : say(t.label)); o.translate = false; return o })); return {row: make("label", {}, make("span", {}, make("b", {}, say(title))), c), show: () => { if (document.activeElement !== c) c.value = now() }} }
    const picks = [...(d.tracks.length > 1 ? [pick("Audio", d.tracks, () => is!.audio, audio => order("tracks", {audio}))] : []), ...(d.subs.length ? [pick("Subtitles", [{id: "", label: "Off", lang: "", default: false}, ...d.subs], () => is!.sub, sub => order("tracks", {sub}))] : [])]
    let drawn = ""
    tick = () => {
      if (!is || is.idle) return
      const p = dragging ? +line.value : inside(place()), state = is.paused ? "play" : "pause"
      if (!dragging) line.value = String(p)
      line.style.setProperty("--at", String(is.length ? p / is.length : 0)); gone.textContent = clock(p); left.textContent = "-" + clock(is.length - p)
      if (state !== drawn) { drawn = state; main.replaceChildren(sign(state)); main.ariaLabel = say(state === "play" ? "Play" : "Pause") }
      if (document.activeElement !== loud) loud.value = String(is.volume)
      loud.style.setProperty("--at", loud.value); picks.forEach(x => x.show())
    }
    title.textContent = d.title
    at.replaceChildren(make("div", {className: "remote"}, title, make("div", {className: "scrub"}, line, make("div", {}, gone, left)), make("div", {className: "keys"}, skip(-d.back, "Back {} seconds"), main, skip(d.ahead, "Forward {} seconds")),
      make("label", {className: "loud"}, sign("sound"), loud), make("div", {className: "group"}, ...picks.map(x => x.row)), make("button", {type: "button", onclick: () => order("stop")}, say("Stop"))))
    tick()
  }
  if (steers) setInterval(() => tick(), 500)
  // ---------- the page
  const note = make("p"), go = make("button", {className: "main", type: "button"}), title = make("h1"), tracks = make("div", {className: "group"}), shift = make("input", {type: "range", min: "-600", max: "600", step: "20", value: String(late), ariaLabel: "Sound timing"}), shown = make("b")
  note.setAttribute("role", "status"); title.translate = false
  go.onclick = () => {
    wants = !wants
    if (wants) { sound.play().catch(() => {}); follow() } else sound.pause()   // here, because a phone only lets a tap start sound
    draw()
  }
  shift.oninput = () => { late = +shift.value; keep("listenLate", String(late)); draw(); follow() }
  function draw() {
    if (!is) return
    title.textContent = is.title; go.textContent = say(wants ? "Stop listening" : "Listen")
    note.textContent = say(!wants ? "Connect your headphones first" : is.paused ? "Paused" : "In sync")
    shown.textContent = late ? `${late > 0 ? "+" : "−"}${Math.abs(late / 1000).toFixed(2)} s` : "0 s"
    for (const [i, b] of [...tracks.children].entries()) b.ariaPressed = String(is.tracks[i]?.id === track)
    if ("mediaSession" in navigator) navigator.mediaSession.metadata = new MediaMetadata({title: is.title, artist: "Mizly"})
  }
  function dressTracks() {
    tracks.hidden = is!.tracks.length < 2
    tracks.replaceChildren(...is!.tracks.map(t => make("button", {type: "button", onclick: () => { if (t.id === track) return; track = t.id; try { keep("listenLang", new Intl.Locale(t.lang).language) } catch {}; draw(); load().catch(fail) }}, make("b", {translate: false}, t.label))))
  }
  function heard(d: Where) {
    if (d.over) { is = null; step = -2; hls?.destroy(); sound.pause(); sound.removeAttribute("src"); only("Playback ended", "You can close this page."); return }
    const before = is; is = d
    if (steers) {
      if (d.idle) { if (before?.step !== d.step) only("Nothing is playing", "The remote is back when something plays.") }
      else if (before?.step !== d.step) dressRemote(); else { title.textContent = d.title; tick() }
      return
    }
    if (!before) at.replaceChildren(title, go, note, tracks, make("div", {className: "timing"}, make("label", {}, make("b", {}, say("Sound timing")), make("small", {}, say("Adjust this if the audio is early or late"))), make("span", {}, say("Earlier")), shift, make("span", {}, say("Later")), shown))
    if (before?.step !== d.step) { dressTracks(); load().catch(fail) }
    if (!before || before.paused !== d.paused || before.step !== d.step) draw()
    follow()
  }
  async function listen() {
    await learnWords().catch(() => {})
    for (let wait = 500; ; wait = Math.min(wait * 2, 8000)) {
      try {
        if (!clocks.length) for (let n = 0; n < 5; n++) await learnClock()
        const r = await fetch(here + me + "/where", {cache: "no-store"})
        if (r.status === 404) return only("Playback ended", "You can close this page.")
        if (r.status === 429) return only("Too many phones are connected", "Close this page on another phone first.")
        const lines = r.body!.pipeThrough(new TextDecoderStream()).getReader()
        for (let text = ""; ;) {
          const {done, value} = await lines.read()
          if (done) break
          text += value; wait = 500
          const all = text.split("\n"); text = all.pop()!
          for (const line of all) if (line) { const d = JSON.parse(line) as Where; heard(d); if (d.over) return }
        }
      } catch {}
      if (is) (steers ? title : note).textContent = say("Reconnecting…")
      await new Promise(ok => setTimeout(ok, wait))
    }
  }
  if (key) { Object.assign(window, {listenTest: () => ({gap: is && clocks.length ? gap() : null, at: sound.currentTime, paused: sound.paused, ready: sound.readyState, rate: sound.playbackRate, trip: Math.min(...clocks.map(c => c.trip))})}); void listen() }
}
