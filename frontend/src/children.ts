import {Events} from "@wailsio/runtime";
import {ArchiveService, type ChildCard} from "../bindings/enrollsy-archive";
import {clear, h, icon} from "./dom";
import {appHeader, errorBox, loadingBox} from "./chrome";
import {initials, plural, relativeTime, shortDate} from "./format";
import type {Ctx} from "./main";
import {appFooter} from "./footer";

// Sync state survives moving between screens.
export const syncState = {
    running: false,
    progress: new Map<string, string>(),
    newLines: [] as string[],
    error: "",
};
const listeners = new Set<() => void>();
export const onSyncChange = (f: () => void) => {
    listeners.add(f);
    return () => listeners.delete(f);
};
const notify = () => listeners.forEach((f) => f());

Events.On("sync:progress", (ev) => {
    const p = ev.data;
    if (p.note) {
        syncState.progress.set(p.child, p.note);
    } else if (p.done) {
        syncState.progress.set(p.child, p.error ? `Problem: ${p.error}` : `Up to date · ${plural(p.new, "new post")}`);
    } else {
        syncState.progress.set(p.child, `Checking page ${p.page || 1}… ${p.new ? plural(p.new, "new post") : ""}`);
    }
    if (p.line) syncState.newLines.unshift(p.line);
    notify();
});

// The backend says when any sync starts or ends: from a button, the tray or
// the schedule.
Events.On("sync:state", (ev) => {
    const st = ev.data;
    if (st.running) {
        syncState.running = true;
        syncState.progress.clear();
        syncState.newLines = [];
        syncState.error = "";
    } else {
        syncState.running = false;
        syncState.error = (st.error ?? "").replace(/^Error: /, "");
    }
    notify();
});

export async function startSync() {
    if (syncState.running) return;
    try {
        await ArchiveService.Sync(false);
    } catch (e) {
        // The sync:state event carries the error; this covers "already running".
        if (!syncState.error) {
            syncState.error = String(e).replace(/^Error: /, "");
            notify();
        }
    }
}

export async function initSyncState() {
    const st = await ArchiveService.GetStatus();
    syncState.running = st.syncing;
    notify();
}

export function renderChildren(root: HTMLElement, ctx: Ctx) {
    const st = ctx.status;
    const grid = h("div", {class: "card-grid"}, loadingBox("Loading your archive…"));
    const banner = h("div");
    let cards: ChildCard[] = [];

    root.append(
        appHeader(st, () => ctx.go("#/")),
        h("main", {class: "page"},
            h("div", {class: "page-head"}, h("h1", {}, "Your children")),
            banner, grid),
        appFooter(st));

    const paintButtons = () => {
        clear(banner);
        if (syncState.error) banner.appendChild(errorBox(syncState.error));
        if (!syncState.running && syncState.newLines.length) {
            banner.appendChild(h("details", {class: "callout callout-safe new-posts"},
                h("summary", {}, icon("check"), plural(syncState.newLines.length, "new post"), " saved"),
                h("ul", {}, syncState.newLines.slice(0, 50).map((l) => h("li", {}, l)))));
        }
    };

    // Cards are built once per load; sync progress only repaints each card's
    // status line, so the card under the pointer isn't replaced mid-click.
    const statusSlots = new Map<string, {slot: HTMLElement, key: string, card: ChildCard}>();

    const paintCards = () => {
        clear(grid);
        statusSlots.clear();
        if (!cards.length) {
            grid.appendChild(h("p", {class: "muted"}, "No children are being archived."));
        }
        for (const c of cards) grid.appendChild(card(c));
        paintStatus();
    };

    const paintStatus = () => {
        for (const entry of statusSlots.values()) {
            const c = entry.card;
            const live = syncState.progress.get(c.name);
            const busy = !!live && syncState.running && !live.startsWith("Up to");
            const key = `${live ?? ""}|${busy}|${c.lastError}|${c.lastSynced}`;
            if (key === entry.key) continue;
            entry.key = key;
            let status: HTMLElement;
            if (live) {
                status = h("div", {class: `sync-line ${busy ? "busy" : ""}`}, icon("sync", busy ? "icon spin" : "icon"), live);
            } else if (c.lastError) {
                status = h("div", {class: "sync-line bad", title: c.lastError}, icon("alert"), "Last sync failed");
            } else {
                status = h("div", {class: "sync-line"}, icon("check"),
                    c.lastSynced ? `Synced ${relativeTime(c.lastSynced)}` : "Not synced yet");
            }
            entry.slot.replaceChildren(status);
        }
    };

    const card = (c: ChildCard) => {
        const s = c.stats;
        const status = h("div", {style: "display: contents"});
        statusSlots.set(c.name, {slot: status, key: "", card: c});
        const stat = (n: number, label: string, ic: Parameters<typeof icon>[0]) =>
            h("div", {class: "stat"}, icon(ic), h("strong", {}, n.toLocaleString()), h("span", {}, label));
        return h("a", {class: "child-card", href: `#/child/${encodeURIComponent(c.name)}`},
            h("div", {class: "child-card-top"},
                h("div", {class: "avatar avatar-lg"}, initials(c.firstName, c.lastName)),
                h("div", {},
                    h("div", {class: "child-name"}, c.firstName, " ", h("span", {class: "last"}, c.lastName)),
                    status)),
            h("div", {class: "stats"},
                stat(s.photos, s.photos === 1 ? "photo" : "photos", "photo"),
                stat(s.videos, s.videos === 1 ? "video" : "videos", "video"),
                stat(s.notes, s.notes === 1 ? "note" : "notes", "note"),
                stat(s.activities, "daily", "activity")),
            h("div", {class: "child-card-foot muted small"},
                s.total ? `Latest post ${shortDate(s.newest ?? "")} · since ${shortDate(s.oldest ?? "")}` : "No posts yet"));
    };

    const load = async () => {
        try {
            cards = await ArchiveService.ListChildren() ?? [];
            paintCards();
        } catch (e) {
            clear(grid);
            grid.appendChild(errorBox(String(e)));
        }
    };

    let wasRunning = syncState.running;
    const off = onSyncChange(() => {
        if (!document.body.contains(grid)) {
            off();
            return;
        }
        paintButtons();
        paintStatus();
        if (wasRunning && !syncState.running) void load(); // fresh counts
        wasRunning = syncState.running;
    });
    paintButtons();
    void load().then(() => {
        if (ctx.startSync) void startSync();
    });
}
