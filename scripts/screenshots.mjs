// Takes the README screenshots from the demo app. Start a fresh demo first
// (Windows; log out of the demo, or delete %APPDATA%\enrollsy-archive-demo\config.json):
//
//   $env:ENROLLSY_ARCHIVE_DEMO_DEBUG_PORT = "9333"
//   bin\enrollsy-archive.exe --demo
//   node scripts/screenshots.mjs [outDir]
//
// Paths that would show the Windows user name are replaced on screen with a
// made-up one before each picture.
import {mkdirSync} from "node:fs";
import {join} from "node:path";
import {connect} from "./cdp.mjs";

const out = process.argv[2] ?? "docs/screenshots";
const theme = process.env.THEME ?? "light";
mkdirSync(out, {recursive: true});
const c = await connect(Number(process.env.PORT ?? 9333));
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

await c.send("Emulation.setDeviceMetricsOverride", {width: 1180, height: 780, deviceScaleFactor: 2, mobile: false});
await c.send("Emulation.setEmulatedMedia", {features: [{name: "prefers-color-scheme", value: theme}]});

const helpers = `
  window.__btn = (label) => [...document.querySelectorAll("button")].find((b) => b.textContent.trim() === label);
  window.__type = (el, v) => { el.value = v; el.dispatchEvent(new Event("input", {bubbles: true})); };
  window.__fakePaths = () => {
    const walker = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
    for (let n; (n = walker.nextNode());) n.nodeValue = n.nodeValue.replace(/[A-Z]:\\\\Users\\\\[^\\\\]+/gi, "C:\\\\Users\\\\Pat");
    for (const i of document.querySelectorAll("input")) i.value = i.value.replace(/[A-Z]:\\\\Users\\\\[^\\\\]+/gi, "C:\\\\Users\\\\Pat");
    for (const el of document.querySelectorAll(".footer-path, .path span")) el.textContent = el.textContent.replace(/ Demo$/, "");
    if (!document.getElementById("shot-css")) document.head.append(Object.assign(document.createElement("style"),
      {id: "shot-css", textContent: "::-webkit-scrollbar { display: none; } * { scrollbar-width: none; }"}));
  };`;
const page = async (js) => c.evaluate(`(async () => { ${helpers} ${js} })()`);
const shot = async (name) => {
    await page(`__fakePaths(); document.activeElement?.blur?.();`);
    await sleep(400);
    await c.shot(join(out, `${name}.png`));
    console.log("saved", name);
};

// 1. School
await c.waitFor(`document.querySelector("h2")?.textContent === "Which school?"`);
await page(`__type(document.querySelector("input"), "app.enrollsy.com/sign-in/sunny-hill"); __btn("Find school").click();`);
await c.waitFor(`document.querySelector(".school-found")`);
await shot("setup-1-school");
await page(`__btn("Continue").click();`);

// 2. Sign in
await c.waitFor(`document.querySelector("input[type=password]")`);
await page(`__type(document.querySelector("input[type=email]"), "parent@example.com");
            __type(document.querySelector("input[type=password]"), "demo-password");`);
await shot("setup-2-sign-in");
await page(`__btn("Sign in").click();`);

// 3. Folder
await c.waitFor(`document.querySelector("h2")?.textContent.startsWith("Where should")`);
await shot("setup-3-folder");
await page(`__btn("Continue").click();`);

// 4. Children
await c.waitFor(`__btn("Finish setup") || [...document.querySelectorAll("button")].find((b) => b.textContent.trim() === "Finish setup")`);
await shot("setup-4-children");
await page(`[...document.querySelectorAll("button")].find((b) => b.textContent.trim() === "Finish setup").click();`);

// Home, once the first sync is done (reloaded so the cards show "Synced")
await c.waitFor(`document.querySelector(".child-card")`);
await c.waitFor(`!document.querySelector(".sync-line.busy")`, 300000);
await page(`location.hash = "#/"; location.reload();`);
await sleep(1500);
await c.waitFor(`document.querySelector(".child-card")`);
await sleep(800);
await shot("home");

const imagesLoaded = `[...document.querySelectorAll("img")].every((i) => i.complete && i.naturalWidth > 0)`;

// A child's timeline, then their photos
await page(`document.querySelector(".child-card").click();`);
await c.waitFor(`document.querySelector(".tab")`);
await page(`[...document.querySelectorAll(".tab")].find((t) => t.textContent.includes("Everything")).click();`);
await c.waitFor(`document.querySelector(".post-main")`);
await c.waitFor(imagesLoaded).catch(() => {});
await sleep(800);
await shot("child-timeline");
await page(`[...document.querySelectorAll(".tab")].find((t) => t.textContent.includes("Photos")).click();`);
await c.waitFor(`document.querySelector(".thumb img")`);
await c.waitFor(imagesLoaded).catch(() => {});
await sleep(800);
await shot("child-photos");

// Settings
await page(`location.hash = "#/settings";`);
await c.waitFor(`document.querySelector("#settings-account, .settings-section, section")`);
await sleep(1000);
await shot("settings");

c.close();
