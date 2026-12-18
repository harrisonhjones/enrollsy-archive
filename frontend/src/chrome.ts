import {Browser, Events} from "@wailsio/runtime";
import {ArchiveService, type Status, type UpdateState} from "../bindings/enrollsy-archive";
import {clear, h, icon, type Kid} from "./dom";
import {schoolMonogram, shortDate} from "./format";
import {renderMarkdown} from "./markdown";

// The bar at the top of the signed-in screens: who is signed in, at which
// school, settings, and a clear way to log out. Below it, an update banner
// appears when there is something to say.
export function appHeader(st: Status, onLoggedOut: () => void): HTMLElement {
    const banner = h("div", {class: "update-slot"});
    const paintUpdate = (u: UpdateState) => {
        clear(banner);
        const v = u.info?.latest ?? "";
        if (u.installed) {
            banner.appendChild(h("div", {class: "update-banner"}, icon("check"),
                h("span", {}, `Version ${v} is installed. Restart to start using it, or close the window and it switches over by itself.`),
                whatsNewLink(u.info),
                h("button", {class: "btn btn-primary btn-sm", onclick: () => ArchiveService.Restart()}, "Restart now")));
        } else if (u.installing) {
            banner.appendChild(h("div", {class: "update-banner"}, icon("sync", "icon spin"), h("span", {}, `Installing version ${v}…`)));
        } else if (u.info?.available) {
            const update = h("button", {
                class: "btn btn-primary btn-sm", onclick: () => {
                    update.disabled = true;
                    void ArchiveService.InstallUpdate();
                },
            }, "Update");
            banner.appendChild(h("div", {class: "update-banner"}, icon("sync"),
                h("span", {}, `Version ${v} is available (you have ${u.info.current}).`), whatsNewLink(u.info), update));
        }
    };
    void ArchiveService.GetUpdateState().then(paintUpdate);
    const off = Events.On("update:state", (ev) => {
        if (!document.body.contains(banner)) {
            off();
            return;
        }
        paintUpdate(ev.data);
    });

    return h("div", {class: "appbar-wrap"},
        h("header", {class: "appbar"},
            h("a", {class: "brand", href: "#/"}, h("img", {class: "brand-mark", src: "/favicon.svg", alt: ""}), "Enrollsy Archive"),
            h("div", {class: "account"},
                schoolBadge(st.schoolName, st.schoolLogo),
                h("div", {class: "account-text"},
                    h("div", {class: "account-school"}, st.schoolName || "Your school"),
                    h("div", {class: "account-email"}, "Signed in as ", h("strong", {}, st.email || "unknown account"))),
                h("a", {class: "btn btn-quiet", href: "#/settings", title: "Settings"}, icon("gear"), "Settings"),
                h("button", {class: "btn btn-quiet", onclick: () => confirmLogout(st, onLoggedOut)},
                    icon("logout"), "Log out"))),
        banner);
}

// schoolBadge shows the school's logo, or its initials if there is none.
export function schoolBadge(name: string, logo: string, large = false): HTMLElement {
    const mono = h("div", {class: `school-badge ${large ? "school-badge-lg" : ""}`, title: name}, schoolMonogram(name || "School"));
    if (!logo) return mono;
    const img = h("img", {class: `school-logo ${large ? "school-logo-lg" : ""}`, src: logo, alt: name, title: name});
    img.addEventListener("error", () => img.replaceWith(mono));
    return img;
}

export function confirmLogout(st: Status, onLoggedOut: () => void) {
    const err = h("p", {class: "form-error", hidden: true});
    modal("Log out?", [
        h("p", {}, "You'll be signed out of ", h("strong", {}, st.email || "this account"), " at ",
            h("strong", {}, st.schoolName || "your school"), ". The app will forget these settings, so ",
            h("strong", {}, "the next time you open it you'll need to go through setup again"), "."),
        h("div", {class: "callout callout-safe"}, icon("check"),
            h("div", {}, h("strong", {}, "Your archive will NOT be deleted."),
                " Every photo, video and note already saved stays in ",
                h("code", {}, st.archiveDir || "the archive folder"),
                ". If you set up again with the same folder, the app picks up where it left off.")),
        err,
    ], [
        {label: "Cancel", kind: "quiet"},
        {
            label: "Log out", kind: "danger", action: async () => {
                try {
                    await ArchiveService.Logout();
                    onLoggedOut();
                } catch (e) {
                    err.textContent = String(e);
                    err.hidden = false;
                    return false;
                }
                return true;
            },
        },
    ]);
}

interface ModalButton {
    label: string;
    kind: "primary" | "quiet" | "danger";
    action?: () => unknown | Promise<unknown>; // return false to keep the dialog open
}

export function modal(title: string, body: Kid[], buttons: ModalButton[]): HTMLElement {
    const close = () => {
        overlay.remove();
        document.removeEventListener("keydown", onKey);
    };
    const onKey = (e: KeyboardEvent) => {
        if (e.key === "Escape") close();
    };
    document.addEventListener("keydown", onKey);
    const btns = buttons.map((b) => {
        const el = h("button", {
            class: `btn btn-${b.kind}`, onclick: async () => {
                if (b.action) {
                    el.disabled = true;
                    const keep = (await b.action()) === false;
                    el.disabled = false;
                    if (keep) return;
                }
                close();
            },
        }, b.label);
        return el;
    });
    const overlay = h("div", {
        class: "overlay", onclick: (e: Event) => {
            if (e.target === overlay) close();
        },
    }, h("div", {class: "dialog", role: "dialog", "aria-modal": "true"},
        h("h2", {}, title), ...body, h("div", {class: "dialog-actions"}, btns)));
    document.body.appendChild(overlay);
    setTimeout(() => btns[btns.length - 1]?.focus(), 0);
    return overlay;
}

// loadingBox says something is on its way. It fades in after a moment, so a
// quick load doesn't flash it.
export function loadingBox(msg: string): HTMLElement {
    return h("div", {class: "loading muted", role: "status"}, icon("sync", "icon spin"), h("span", {}, msg));
}

export function errorBox(msg: string): HTMLElement {
    return h("div", {class: "callout callout-error"}, icon("alert"), h("div", {}, msg));
}

// toggle is a labelled on/off switch with an optional explanation.
export function toggle(label: string, help: string, checked: boolean, onchange: (on: boolean) => void): HTMLElement {
    const box = h("input", {type: "checkbox", role: "switch", checked, onchange: () => onchange(box.checked)});
    return h("label", {class: "toggle"},
        h("span", {class: "toggle-text"}, h("span", {class: "toggle-label"}, label), help ? h("span", {class: "muted small"}, help) : null),
        box, h("span", {class: "switch", "aria-hidden": "true"}));
}

// segmented is a row of mutually exclusive choices.
export function segmented<T extends string>(options: {value: T; label: string; ic?: Parameters<typeof icon>[0]}[], value: T, onchange: (v: T) => void): HTMLElement {
    const el = h("div", {class: "segmented", role: "radiogroup"});
    const paint = (v: T) => {
        clear(el);
        for (const o of options) {
            el.appendChild(h("button", {
                class: o.value === v ? "active" : "", role: "radio", "aria-checked": String(o.value === v),
                onclick: () => {
                    paint(o.value);
                    onchange(o.value);
                },
            }, o.ic ? icon(o.ic) : null, o.label));
        }
    };
    paint(value);
    return el;
}

export const TELEMETRY_HELP = "Once when setup finishes (with how long it took), then once a day: app version, operating system, rough region and time zone, which settings are on, your school's Enrollsy ID, number of children and archive size in ranges, and whether syncs and updates work. Unexpected errors are reported too, with names, paths and IDs removed. Never names, your email, photos or post content.";
export const EXIF_HELP = "Writes who posted each photo, its caption and the class into the photo file, so Windows, Photos and other apps show them. Adds a small step to each download.";
export const JSON_HELP = "Keeps a .json file with the full post data next to each photo. The app keeps its own copy in a hidden folder either way.";

type ReleaseInfo = NonNullable<UpdateState["info"]>;

// whatsNewLink opens the release notes of an update, if it has any.
export function whatsNewLink(info: ReleaseInfo | null | undefined, cls = "link banner-link"): HTMLElement | null {
    if (!info || (!info.notes && !info.url)) return null;
    return h("button", {class: cls, onclick: () => showReleaseNotes(info)}, "What's new");
}

// showReleaseNotes shows an update's notes (Markdown from GitHub, shown as
// plain text) with a link to the release page.
export function showReleaseNotes(info: ReleaseInfo) {
    const buttons: ModalButton[] = [];
    if (info.url) buttons.push({label: "View on GitHub", kind: "quiet", action: () => Browser.OpenURL(info.url)});
    buttons.push({label: "Close", kind: "primary"});
    modal(`What's new in ${info.latest}`, [
        h("div", {class: "release-notes"}, info.notes?.trim() ? renderMarkdown(info.notes) : "This release has no notes."),
    ], buttons);
}

// newerVersion reports whether version a is newer than b ("0.10.0" > "0.9.1").
export function newerVersion(a: string, b: string): boolean {
    const pa = a.replace(/^v/, "").split(".").map((n) => parseInt(n, 10) || 0);
    const pb = b.replace(/^v/, "").split(".").map((n) => parseInt(n, 10) || 0);
    for (let i = 0; i < Math.max(pa.length, pb.length); i++) {
        const x = pa[i] ?? 0, y = pb[i] ?? 0;
        if (x !== y) return x > y;
    }
    return false;
}

// showReleaseHistory lists recent releases, newest first, with their notes.
// With since (the version the user updated from), the releases they gained
// are highlighted and scrolled to.
export function showReleaseHistory(current: string, since = "") {
    const list = h("div", {class: "release-notes release-history"}, h("p", {class: "muted small"}, "Loading…"));
    modal(since ? `What's new in ${current}` : "Release notes", [
        since ? h("p", {class: "muted small"}, `You updated from version ${since}. What's changed since then is highlighted.`) : null,
        list,
    ], [{label: "Close", kind: "primary"}]);
    ArchiveService.GetReleaseNotes().then((rels) => {
        clear(list);
        if (!rels?.length) {
            list.append(h("p", {class: "muted small"}, "There are no release notes yet."));
            return;
        }
        let first: HTMLElement | null = null;
        for (const r of rels) {
            const gained = !!since && newerVersion(r.version, since) && !newerVersion(r.version, current);
            const el = h("section", {class: gained ? "release release-new" : "release"},
                h("div", {class: "release-head"},
                    h("strong", {}, `Version ${r.version}`),
                    r.version === current ? h("span", {class: "muted"}, "(this version)") : null,
                    r.date ? h("span", {class: "muted small"}, shortDate(r.date)) : null,
                    r.url ? h("button", {class: "link small release-link", title: r.url, onclick: () => Browser.OpenURL(r.url)}, "GitHub") : null),
                r.notes?.trim() ? renderMarkdown(r.notes) : h("p", {class: "muted small"}, "This release has no notes."));
            if (gained && !first) first = el;
            list.append(el);
        }
        if (first) list.scrollTop = first.offsetTop; // the list is position: relative
    }).catch((e) => {
        clear(list);
        list.append(errorBox(`Couldn't load the release notes: ${String(e).replace(/^Error: /, "")}`));
    });
}
