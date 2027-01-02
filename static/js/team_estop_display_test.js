// Run with: node --test static/js/team_estop_display_test.js
const assert = require("node:assert");
const fs = require("node:fs");
const path = require("node:path");
const test = require("node:test");
const vm = require("node:vm");

// openDisplay runs the display's script with a stand-in for jQuery that only keeps what each element was told, and
// returns those elements and the script's own variables. The display is connected, set up and logged in.
function openDisplay() {
  const elements = {};
  const jQuery = (selector) => {
    if (typeof selector === "function") {
      return undefined; // The page's start, which needs a browser.
    }
    const element = elements[selector] ||= { attributes: {}, shown: false };
    const chain = {
      attr: (name, value) => { element.attributes[name] = value; return chain; },
      prop: (name, value) => { element[name] = value; return chain; },
      text: (value) => { element.text = value; return chain; },
      html: (value) => { element.text = value; return chain; },
      toggle: (shown) => { element.shown = shown; return chain; },
    };
    return chain;
  };
  const context = { $: jQuery, Date, console };
  vm.createContext(context);
  vm.runInContext(fs.readFileSync(path.join(__dirname, "team_estop_display.js"), "utf8"), context);
  vm.runInContext('station = "R1"; stationValid = true; authorized = true; websocketOpen = true;', context);
  const status = (fields) => context.handleArenaStatus({
    DriverStationsInControl: false, ...fields, AllianceStations: { R1: { EStop: false, AStop: false, ...fields.station } },
  });
  const banners = () => ["#disconnectedBanner", "#dsInControlBanner", "#loginRequired"]
    .filter((id) => elements[id] && elements[id].shown);
  return { elements, context, status, banners };
}

test("the buttons work and no notice is shown while Galaxia holds the robots", () => {
  const { elements, context, status, banners } = openDisplay();
  context.matchState = "COUNTDOWN";
  status({});
  for (const id of ["#eStopButton", "#aStopButton"]) {
    assert.strictEqual(elements[id].disabled, false, id);
    assert.strictEqual(elements[id].attributes["data-unavailable"], false, id);
  }
  assert.deepStrictEqual(banners(), []);
  status({ station: { EStop: true } });
  assert.strictEqual(elements["#eStopButton"].text, "E-STOPPED");
});

test("with the driver stations in control no button looks as if it stops or has stopped a robot", () => {
  const { elements, context, status, banners } = openDisplay();
  context.matchState = "COUNTDOWN";
  status({ DriverStationsInControl: true, station: { EStop: true, AStop: true } });
  assert.strictEqual(elements.body.attributes["data-ds-in-control"], true);
  assert.deepStrictEqual(banners(), ["#dsInControlBanner"]);
  for (const [id, text] of [["#eStopButton", "E-STOP"], ["#aStopButton", "A-STOP"]]) {
    assert.strictEqual(elements[id].disabled, true, id);
    assert.strictEqual(elements[id].attributes["data-latched"], false, id);
    assert.strictEqual(elements[id].text, text);
  }

  // Galaxia takes the robots back: the buttons work again at once.
  status({});
  assert.strictEqual(elements.body.attributes["data-ds-in-control"], false);
  assert.deepStrictEqual(banners(), []);
  assert.strictEqual(elements["#eStopButton"].disabled, false);
  assert.strictEqual(elements["#aStopButton"].disabled, false);
});

test("one notice is shown at a time, a lost connection before all others", () => {
  const { context, status, banners } = openDisplay();
  context.handleAuthorization({ Authorized: false });
  status({});
  assert.deepStrictEqual(banners(), ["#loginRequired"]);
  status({ DriverStationsInControl: true });
  assert.deepStrictEqual(banners(), ["#dsInControlBanner"]);
  context.websocketOpen = false;
  context.updateConnection();
  assert.deepStrictEqual(banners(), ["#disconnectedBanner"]);
});
