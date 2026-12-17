import {ArchiveService, type ChildCard} from "../bindings/enrollsy-archive";
import type {PostSummary} from "../bindings/enrollsy-archive/internal/archive";
import {clear, h, icon, type Kid} from "./dom";
import {appHeader, errorBox} from "./chrome";
import {dayKey, initials, longDate, mediaURL, monthLabel, plural, relativeTime, timeOfDay} from "./format";
import {onSyncChange, syncState} from "./children";
import type {Ctx} from "./main";
import {appFooter} from "./footer";

const PAGE = 120;

interface Tab {
    key: string; // category for ChildPosts; "" = everything
    label: string;
    count: (c: ChildCard) => number;
    ic: Parameters<typeof icon>[0];
}

const TABS: Tab[] = [
    {key: "photo", label: "Photos", count: (c) => c.stats.photos, ic: "photo"},
    {key: "video", label: "Videos", count: (c) => c.stats.videos, ic: "video"},
    {key: "note", label: "Notes", count: (c) => c.stats.notes, ic: "note"},
    {key: "activity", label: "Daily activity", count: (c) => c.stats.activities, ic: "activity"},
    {key: "", label: "Everything", count: (c) => c.stats.total, ic: "sync"},
];

export function renderChild(root: HTMLElement, ctx: Ctx, name: string) {
    const head = h("div", {class: "child-head"});
    const tabs = h("nav", {class: "tabs"});
    const content = h("div", {class: "feed"});
    root.append(
        appHeader(ctx.status, () => ctx.go("#/")),
        h("main", {class: "page"},
            h("a", {class: "back", href: "#/"}, icon("back"), "All children"),
            head, tabs, content),
        appFooter(ctx.status));

    let card: ChildCard | undefined;
    let tab = "";

    const paintHead = () => {
        if (!card) return;
        const c = card;
        const live = syncState.progress.get(c.name);
        clear(head);
        head.append(
            h("div", {class: "avatar avatar-xl"}, initials(c.firstName, c.lastName)),
            h("div", {class: "child-head-text"},
                h("h1", {}, c.firstName, " ", c.lastName),
                h("div", {class: "muted"}, c.stats.total
                    ? `${plural(c.stats.total, "post")} · ${live ?? (c.lastSynced ? `synced ${relativeTime(c.lastSynced)}` : "not synced yet")}`
                    : "No posts yet")),
            h("div", {class: "page-actions"},
                h("button", {class: "btn btn-quiet", onclick: () => ArchiveService.OpenFolder(c.name)}, icon("folder"), "Open folder")));
    };

    const paintTabs = () => {
        if (!card) return;
        clear(tabs);
        for (const t of TABS) {
            const n = t.count(card);
            tabs.appendChild(h("button", {
                class: `tab ${t.key === tab ? "active" : ""}`, onclick: () => {
                    tab = t.key;
                    paintTabs();
                    void showTab();
                },
            }, icon(t.ic), t.label, h("span", {class: "count"}, n.toLocaleString())));
        }
    };

    // The feed loads a page at a time as you scroll.
    let gen = 0;
    const showTab = async () => {
        const my = ++gen;
        clear(content);
        const list = h("div", {class: `feed-${tab || "all"}`});
        const lb = new Lightbox();
        const sentinel = h("div", {class: "sentinel muted small"}, "Loading…");
        content.append(list, sentinel);
        let offset = 0;
        let total = Infinity;
        let lastGroup = "";
        let group: HTMLElement = list;

        const more = async () => {
            if (my !== gen || offset >= total) return;
            const page = await ArchiveService.ChildPosts(name, tab, offset, PAGE);
            const posts = page?.posts ?? [];
            if (my !== gen || !page) return;
            total = page.total;
            offset += posts.length;
            for (const p of posts) {
                const key = tab === "activity" ? dayKey(p.time) : monthLabel(p.time);
                if (key !== lastGroup) {
                    lastGroup = key;
                    list.appendChild(h("h3", {class: "group-head"}, tab === "activity" ? longDate(p.time) : key));
                    group = h("div", {class: tab === "photo" ? "photo-grid" : tab === "video" ? "video-grid" : "post-list"});
                    list.appendChild(group);
                }
                renderPost(group, p, tab, lb);
            }
            if (total === 0) {
                sentinel.textContent = "Nothing here yet.";
            } else if (offset >= total) {
                sentinel.textContent = `That's everything: ${plural(total, tab === "photo" ? "photo post" : "post")}.`;
                io.disconnect();
            }
        };
        const io = new IntersectionObserver((entries) => {
            if (entries.some((e) => e.isIntersecting)) void more();
        }, {rootMargin: "1200px"});
        io.observe(sentinel);
        try {
            await more();
        } catch (e) {
            clear(content);
            content.appendChild(errorBox(String(e)));
        }
    };

    const load = async () => {
        try {
            const cards = await ArchiveService.ListChildren() ?? [];
            card = cards.find((c) => c.name === name);
            if (!card) {
                ctx.go("#/");
                return;
            }
            if (tab === "" && !content.hasChildNodes()) {
                tab = card.stats.photos ? "photo" : "";
            }
            paintHead();
            paintTabs();
            await showTab();
        } catch (e) {
            clear(content);
            content.appendChild(errorBox(String(e)));
        }
    };

    let wasRunning = syncState.running;
    const off = onSyncChange(() => {
        if (!document.body.contains(head)) {
            off();
            return;
        }
        paintHead();
        if (wasRunning && !syncState.running) void load();
        wasRunning = syncState.running;
    });
    void load();
}

function meta(p: PostSummary): string {
    return [p.by, p.class].filter(Boolean).join(" · ");
}

// Opens the file itself in the computer's default app (Photos, a video player).
function openFile(path: string) {
    ArchiveService.OpenMedia(path).catch((e) => alert(String(e).replace(/^Error: /, "")));
}

// Shows the file in Explorer (Finder, or the file manager) with it selected.
function showFile(path: string) {
    ArchiveService.ShowMedia(path).catch((e) => alert(String(e).replace(/^Error: /, "")));
}

function thumb(p: PostSummary, path: string, lb: Lightbox): HTMLElement {
    const i = lb.add(p, path);
    return h("button", {class: "thumb", onclick: () => lb.open(i), title: longDate(p.time)},
        h("img", {src: mediaURL(path), loading: "lazy", decoding: "async", alt: p.comment || p.label}));
}

// Full-size photo viewer: arrow keys or buttons move between the photos loaded
// so far; buttons open the photo in the default app or show it on disk.
class Lightbox {
    private items: {p: PostSummary; path: string}[] = [];
    private i = 0;
    private el?: HTMLElement;
    private img = h("img", {class: "lb-img", alt: ""});
    private caption = h("div", {class: "lb-caption"});
    private onKey = (e: KeyboardEvent) => {
        if (e.key === "Escape") this.close();
        else if (e.key === "ArrowLeft") this.go(-1);
        else if (e.key === "ArrowRight") this.go(1);
        else return;
        e.preventDefault();
    };

    add(p: PostSummary, path: string): number {
        this.items.push({p, path});
        return this.items.length - 1;
    }

    open(i: number) {
        this.i = i;
        if (!this.el) {
            const cur = () => this.items[this.i].path;
            this.el = h("div", {class: "lightbox", role: "dialog", "aria-modal": "true",
                onclick: (e: MouseEvent) => { if (e.target === this.el || e.target === this.el?.firstChild) this.close(); }},
                h("div", {class: "lb-stage"}, this.img),
                h("button", {class: "lb-nav lb-prev", title: "Previous (←)", onclick: () => this.go(-1)}, icon("back")),
                h("button", {class: "lb-nav lb-next", title: "Next (→)", onclick: () => this.go(1)}, icon("next")),
                h("button", {class: "lb-close", title: "Close (Esc)", onclick: () => this.close()}, icon("close")),
                h("div", {class: "lb-bar"}, this.caption,
                    h("div", {class: "lb-actions"},
                        h("button", {class: "btn btn-sm lb-btn", onclick: () => openFile(cur())}, icon("open"), "Open in photo viewer"),
                        h("button", {class: "btn btn-sm lb-btn", onclick: () => showFile(cur())}, icon("folder"), "Show in folder"))));
        }
        document.body.appendChild(this.el);
        document.addEventListener("keydown", this.onKey);
        this.paint();
    }

    private go(d: number) {
        const n = this.i + d;
        if (n < 0 || n >= this.items.length) return;
        this.i = n;
        this.paint();
    }

    private paint() {
        const {p, path} = this.items[this.i];
        this.img.src = mediaURL(path);
        clear(this.caption);
        this.caption.append(h("strong", {}, `${longDate(p.time)} · ${timeOfDay(p.time)}`));
        if (meta(p)) this.caption.append(h("span", {class: "lb-meta"}, meta(p)));
        if (p.comment) this.caption.append(h("p", {}, p.comment));
        this.el?.querySelector(".lb-prev")?.toggleAttribute("disabled", this.i === 0);
        this.el?.querySelector(".lb-next")?.toggleAttribute("disabled", this.i === this.items.length - 1);
    }

    close() {
        this.el?.remove();
        document.removeEventListener("keydown", this.onKey);
    }
}

function renderPost(group: HTMLElement, p: PostSummary, tab: string, lb: Lightbox) {
    const images = (p.media ?? []).filter((m) => m.kind === "image");
    const videos = (p.media ?? []).filter((m) => m.kind === "video");
    const files = (p.media ?? []).filter((m) => m.kind === "file");

    if (tab === "photo") {
        for (const m of images) group.appendChild(thumb(p, m.path, lb));
        if (!images.length) {
            group.appendChild(h("div", {class: "thumb thumb-missing", title: "The school's post has no file"},
                icon("photo"), h("span", {}, "No file")));
        }
        return;
    }
    const videoEl = (path: string, cls: string) => h("div", {class: cls},
        h("video", {src: mediaURL(path), controls: true, preload: "metadata"}),
        h("button", {class: "btn btn-quiet btn-sm", onclick: () => openFile(path)}, icon("open"), "Open"));
    if (tab === "video") {
        for (const m of videos) {
            group.appendChild(h("figure", {class: "video-card"}, videoEl(m.path, "video-wrap"),
                h("figcaption", {}, h("strong", {}, longDate(p.time)), p.comment ? ` · ${p.comment}` : "")));
        }
        return;
    }

    // Notes, daily activity and the mixed feed: one row per post.
    const body: Kid[] = [];
    if (p.comment) body.push(h("p", {class: "post-text"}, p.comment));
    if (p.fields?.length) body.push(h("ul", {class: "fields"}, p.fields.map((f) => h("li", {}, f.replace(/^- /, "")))));
    if (images.length) body.push(h("div", {class: "post-photos"}, images.map((m) => thumb(p, m.path, lb))));
    for (const m of videos) body.push(videoEl(m.path, "post-video"));
    for (const m of files) {
        body.push(h("button", {class: "link file-link", onclick: () => openFile(m.path)}, icon("note"), m.name));
    }

    const compact = tab === "activity";
    group.appendChild(h("article", {class: `post post-${p.category} ${compact ? "compact" : ""}`},
        h("div", {class: "post-when"},
            compact ? timeOfDay(p.time) : [h("strong", {}, longDate(p.time)), h("span", {}, timeOfDay(p.time))]),
        h("div", {class: "post-main"},
            h("div", {class: "post-title"}, h("span", {class: `tag tag-${p.category}`}, p.label),
                meta(p) ? h("span", {class: "muted small"}, meta(p)) : null),
            body)));
}
