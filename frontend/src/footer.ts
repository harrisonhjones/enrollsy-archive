import {ArchiveService, type Status} from "../bindings/enrollsy-archive";
import {clear, h, icon} from "./dom";
import {futureTime, plural} from "./format";
import {onSyncChange, startSync, syncState} from "./children";

// appFooter is the bar along the bottom of the signed-in screens: the archive
// folder, when the next automatic check runs, and the app version.
export function appFooter(st: Status): HTMLElement {
    const next = h("span", {class: "footer-item"});
    const el = h("footer", {class: "appfooter"},
        h("button", {class: "footer-item link", title: "Open the archive folder", onclick: () => ArchiveService.OpenFolder("")},
            icon("folder", "icon icon-inline"), h("span", {class: "footer-path"}, st.archiveDir)),
        next,
        h("a", {class: "footer-item footer-version", href: "#/settings/updates", title: "Updates are in Settings"},
            st.version === "dev" ? "Development build" : `Version ${st.version}`));

    const paint = async () => {
        const n = await ArchiveService.GetNextCheck();
        clear(next);
        if (syncState.running) {
            next.append(icon("sync", "icon icon-inline spin"), "Checking for new posts now… · ",
                h("button", {class: "link", onclick: () => ArchiveService.CancelSync()}, "stop"));
            return;
        }
        next.append(icon("clock", "icon icon-inline"));
        if (!n?.enabled || !n.at) {
            next.append("Automatic checks: ", h("strong", {}, "disabled"), " · ", h("a", {href: "#/settings/checking"}, "turn on"));
        } else {
            next.append("Next check ", h("strong", {}, futureTime(n.at)), ` · every ${plural(n.everyHours, "hour")} · `,
                h("a", {href: "#/settings/checking"}, "change"));
        }
        next.append(" · ", h("button", {class: "link", onclick: () => void startSync()}, "check for new posts"));
    };

    // Refresh every minute and when a sync starts or ends, while on screen.
    let running = syncState.running;
    const stop = () => {
        window.clearInterval(timer);
        off();
    };
    const timer = window.setInterval(() => document.body.contains(el) ? void paint() : stop(), 60_000);
    const off = onSyncChange(() => {
        if (!document.body.contains(el)) return stop();
        if (running !== syncState.running) void paint();
        running = syncState.running;
    });
    void paint();
    return el;
}
