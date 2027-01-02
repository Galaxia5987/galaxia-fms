// The watch page: every camera that is shown, and the FMS's audience display over them. Its background is see-through, so
// the cameras show whenever the display has nothing of its own. A camera that is clicked fills the page.

import { Player } from "/page/player.js";

const find = id => document.getElementById(id);
const grid = find("cameras"), score = find("score"), says = find("says");
const places = new Map();
let sound = false, wanted = true, audience = false, failed = 0;

function add(camera) {
  const place = document.createElement("div"), off = document.createElement("p"), label = document.createElement("span");
  place.className = "camera";
  off.textContent = "No picture now";
  place.append(off);
  const player = new Player(place, camera.name, { onshow: what => { off.hidden = what !== "nothing"; } });
  place.append(label);
  place.addEventListener("click", () => {
    const large = !place.classList.contains("large");
    for (const other of places.values()) other.place.classList.remove("large");
    place.classList.toggle("large", large);
    arrange();
  });
  grid.append(place);
  player.start();
  places.set(camera.name, { place, player, label });
}

function arrange() {
  const one = !!grid.querySelector(".large");
  grid.classList.toggle("one", one);
  grid.style.gridTemplateColumns = `repeat(${one ? 1 : Math.ceil(Math.sqrt(places.size)) || 1}, minmax(0, 1fr))`;
}

function showScore() {
  const address = !audience || !wanted ? "" : "/displays/audience?displayId=watch-page&audioLatencyMs=0" +
    `&background=transparent&countdown=overlay&overlayLocation=bottom&reversed=false&sound=${sound}&zoomFactor=1`;
  if ((score.getAttribute("src") || "") !== address) {
    if (address) score.setAttribute("src", address);
    else score.removeAttribute("src");
  }
  score.hidden = !address;
  find("with-score").hidden = !audience;
  find("with-score").textContent = wanted ? "Hide the score" : "Show the score";
  find("sound").hidden = !address;
  find("sound").textContent = sound ? "Sound off" : "Sound on";
}

async function refresh() {
  try {
    const answer = await fetch("/now.json", { cache: "no-store", signal: AbortSignal.timeout(6000) });
    if (answer.status === 401) return location.reload();  // The code was changed.
    if (!answer.ok) throw new Error(answer.statusText);
    const now = await answer.json();
    failed = 0;
    for (const camera of now.cameras) {
      if (!places.has(camera.name)) add(camera);
      places.get(camera.name).label.textContent = camera.label;
    }
    for (const [name, { place, player }] of places) {
      if (now.cameras.some(camera => camera.name === name)) continue;
      player.stop();
      place.remove();
      places.delete(name);
    }
    audience = now.audience;
    says.textContent = now.cameras.length ? "" : "No camera is shown now";
  } catch {
    // One lost answer is no reason to take everything off the wall.
    if (++failed > 2) {
      audience = false;
      for (const { place, player } of places.values()) { player.stop(); place.remove(); }
      places.clear();
      says.textContent = "The field does not answer. This page goes on trying.";
    }
  }
  arrange();
  showScore();
  setTimeout(refresh, 3000);
}

find("with-score").onclick = () => { wanted = !wanted; showScore(); };
find("sound").onclick = () => { sound = !sound; showScore(); };
find("full").onclick = () => document.fullscreenElement ? document.exitFullscreen() : document.documentElement.requestFullscreen();

let quiet;
function moved() {
  document.body.classList.remove("still");
  clearTimeout(quiet);
  quiet = setTimeout(() => document.body.classList.add("still"), 4000);
}
for (const kind of ["mousemove", "touchstart", "keydown"]) addEventListener(kind, moved, { passive: true });
moved();
refresh();
