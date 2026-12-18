// The hero carousel: cross-fades through the screenshots with a caption.
// It moves on every few seconds, pauses while pointed at or focused and while
// the tab is hidden, and stops for good once the visitor picks a slide. With
// "reduce motion" set it never moves on its own. Without JavaScript the first
// screenshot and its caption show.
(function () {
  "use strict";
  var EVERY = 6000; // ms per slide: time to read the caption and glance at the picture

  function setup(root) {
    var slides = Array.prototype.slice.call(root.querySelectorAll(".slide"));
    var caption = root.querySelector("[data-caption-text]");
    var controls = root.querySelector("[data-controls]");
    if (slides.length < 2 || !caption || !controls) return;

    var current = 0, timer = null, paused = false, stopped = false;
    var reduce = window.matchMedia && window.matchMedia("(prefers-reduced-motion: reduce)").matches;

    function button(cls, label, text, onclick) {
      var b = document.createElement("button");
      b.type = "button";
      b.className = cls;
      b.setAttribute("aria-label", label);
      if (text) b.textContent = text;
      b.addEventListener("click", onclick);
      return b;
    }

    var dots = slides.map(function (img, i) {
      return button("dot", "Show screenshot " + (i + 1) + ": " + img.getAttribute("data-caption"), "", function () { pick(i); });
    });
    controls.appendChild(button("arrow", "Previous screenshot", "‹", function () { pick(current - 1); }));
    dots.forEach(function (d) { controls.appendChild(d); });
    controls.appendChild(button("arrow", "Next screenshot", "›", function () { pick(current + 1); }));
    controls.hidden = false;

    function show(i) {
      current = (i + slides.length) % slides.length;
      slides.forEach(function (img, j) {
        var on = j === current;
        img.classList.toggle("is-active", on);
        img.setAttribute("aria-hidden", on ? "false" : "true");
        if (on) img.loading = "eager";
      });
      dots.forEach(function (d, j) {
        if (j === current) d.setAttribute("aria-current", "true");
        else d.removeAttribute("aria-current");
      });
      caption.textContent = slides[current].getAttribute("data-caption");
      // Fetch the next picture ahead of time, so the fade never shows a blank.
      slides[(current + 1) % slides.length].loading = "eager";
    }

    function schedule() {
      clearTimeout(timer);
      if (stopped || paused || reduce || document.hidden) return;
      timer = setTimeout(function () { show(current + 1); schedule(); }, EVERY);
    }

    function pick(i) {
      stopped = true; // the visitor is in charge now
      clearTimeout(timer);
      show(i);
    }

    function pause(on) { paused = on; schedule(); }
    root.addEventListener("mouseenter", function () { pause(true); });
    root.addEventListener("mouseleave", function () { pause(false); });
    root.addEventListener("focusin", function () { pause(true); });
    root.addEventListener("focusout", function () { pause(false); });
    document.addEventListener("visibilitychange", schedule);
    root.addEventListener("keydown", function (e) {
      if (e.key === "ArrowLeft") { pick(current - 1); e.preventDefault(); }
      if (e.key === "ArrowRight") { pick(current + 1); e.preventDefault(); }
    });

    show(0);
    schedule();
  }

  function start() {
    Array.prototype.forEach.call(document.querySelectorAll("[data-carousel]"), setup);
  }
  if (document.readyState === "loading") document.addEventListener("DOMContentLoaded", start);
  else start();
})();
