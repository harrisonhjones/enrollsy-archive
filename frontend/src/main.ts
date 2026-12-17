import {ArchiveService, type Status} from "../bindings/enrollsy-archive";
import {clear, h} from "./dom";
import {renderSetup} from "./setup";
import {renderChildren} from "./children";
import {renderChild} from "./child";
import {errorBox} from "./chrome";
import {renderSettings} from "./settings";
import {initSyncState} from "./children";
import {applyTheme} from "./theme";

const root = document.getElementById("app")!;

export interface Ctx {
    status: Status;
    go: (hash: string) => void;
    reload: () => Promise<void>; // re-read status and re-render
    startSync?: boolean;          // run a sync as soon as the children screen opens
}

let firstSyncPending = false;

async function render() {
    let status: Status;
    try {
        status = await ArchiveService.GetStatus();
    } catch (e) {
        clear(root);
        root.appendChild(h("main", {class: "page"}, errorBox(String(e))));
        return;
    }
    const ctx: Ctx = {
        status,
        go: (hash) => {
            if (location.hash === hash) void render();
            else location.hash = hash;
        },
        reload: render,
    };
    applyTheme(status.theme);
    clear(root);
    window.scrollTo(0, 0);
    if (!status.configured) {
        renderSetup(root, () => {
            firstSyncPending = true;
            ctx.go("#/");
        });
        return;
    }
    if (location.hash === "#/settings" || location.hash.startsWith("#/settings/")) {
        renderSettings(root, ctx);
        return;
    }
    const m = location.hash.match(/^#\/child\/(.+)$/);
    if (m) {
        renderChild(root, ctx, decodeURIComponent(m[1]));
        return;
    }
    ctx.startSync = firstSyncPending;
    firstSyncPending = false;
    renderChildren(root, ctx);
}

// Unexpected errors in the window go to the app, which reports them (scrubbed)
// if usage data is on.
let reported = 0;
function reportError(err: unknown) {
    if (reported++ >= 5) return; // a few per session is plenty
    const e = err instanceof Error ? err : new Error(String(err));
    ArchiveService.ReportWindowError(`${e.name}: ${e.message}`, e.stack ?? "").catch(() => {});
}
window.addEventListener("error", (ev) => reportError(ev.error ?? ev.message));
window.addEventListener("unhandledrejection", (ev) => reportError(ev.reason));

window.addEventListener("hashchange", () => void render());
void initSyncState();
void render();
