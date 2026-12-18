// Points the Download button at the right file for this computer and shows
// the latest version. Without JavaScript, or on a phone, the button goes to
// the list of downloads further down, whose links work on their own.
(function () {
  "use strict";
  var repo = "harrisonhjones/enrollsy-archive";
  var names = {
    windows: "Download for Windows",
    "mac-arm": "Download for Mac",
    "mac-intel": "Download for Mac (Intel)",
    linux: "Download for Linux"
  };

  function detect() {
    var ua = navigator.userAgent || "";
    var platform = (navigator.userAgentData && navigator.userAgentData.platform) || navigator.platform || "";
    if (/Android|iPhone|iPad|iPod/i.test(ua)) return null; // phones: no desktop app to offer
    if (/Win/i.test(platform) || /Windows/i.test(ua)) return "windows";
    // Browsers on Apple silicon still say "Intel", so default to Apple silicon:
    // every Mac sold since 2021. The Intel build is listed below.
    if (/Mac/i.test(platform) || /Mac OS X/i.test(ua)) return "mac-arm";
    if (/Linux/i.test(platform) || /Linux/i.test(ua)) return "linux";
    return null;
  }

  function choose(os) {
    var link = document.querySelector('.platform[data-os="' + os + '"]');
    var btn = document.querySelector("[data-primary]");
    if (!link || !btn) return;
    btn.href = link.href;
    btn.textContent = names[os];
    document.querySelectorAll(".platform.yours").forEach(function (el) { el.classList.remove("yours"); });
    link.classList.add("yours");
  }

  function start() {
    var os = detect();
    if (os) choose(os);
    // Chromium can tell an Intel Mac apart; others can't, so keep the default.
    if (os === "mac-arm" && navigator.userAgentData && navigator.userAgentData.getHighEntropyValues) {
      navigator.userAgentData.getHighEntropyValues(["architecture"]).then(function (v) {
        if (v.architecture === "x86") choose("mac-intel");
      }).catch(function () {});
    }

    fetch("https://api.github.com/repos/" + repo + "/releases/latest", {headers: {Accept: "application/vnd.github+json"}})
      .then(function (r) { return r.ok ? r.json() : Promise.reject(r.status); })
      .then(function (rel) {
        var v = String(rel.tag_name || "").replace(/^v/, "");
        if (!/^\d+\.\d+\.\d+$/.test(v)) return;
        var when = rel.published_at ? new Date(rel.published_at).toLocaleDateString(undefined, {year: "numeric", month: "long", day: "numeric"}) : "";
        var text = "Version " + v + (when ? ", released " + when : "");
        var slot = document.querySelector("[data-version]");
        if (slot) slot.textContent = text + " · Free and open source";
        var line = document.querySelector("[data-version-line]");
        if (line) line.textContent = text + ".";
      })
      .catch(function () {}); // offline or rate-limited: the page works without it
  }

  if (document.readyState === "loading") document.addEventListener("DOMContentLoaded", start);
  else start();
})();
