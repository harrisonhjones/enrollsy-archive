import {Events} from "@wailsio/runtime";
import {ArchiveService, type Status, type UpdateState, type WhatsNew} from "../bindings/enrollsy-archive";
import {clear, h, icon} from "./dom";
import {futureTime, plural} from "./format";
import {onSyncChange, startSync, syncState} from "./children";
import {modal, showReleaseHistory} from "./chrome";

// appFooter is the bar along the bottom of the signed-in screens: the archive
// folder, when the next automatic check runs, and the app version.
export function appFooter(st: Status): HTMLElement {
    const next = h("span", {class: "footer-item"});
    const el = h("footer", {class: "appfooter"},
        h("button", {class: "footer-item link", title: "Open the archive folder", onclick: () => ArchiveService.OpenFolder("")},
            icon("folder", "icon icon-inline"), h("span", {class: "footer-path", title: st.archiveDir}, st.archiveDirShort || st.archiveDir)),
        next,
        h("button", {class: "footer-item link footer-feedback", onclick: () => openFeedback(st.email)}, icon("note", "icon icon-inline"), "Send feedback"),
        versionSlot(st));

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

// openFeedback asks for a message and sends it to the developer, with the
// signed-in email for a reply unless the user unticks it.
function openFeedback(email: string) {
    const text = h("textarea", {
        class: "input feedback-text", rows: 7, maxlength: 5000,
        placeholder: "What's working, what isn't, what you'd like to see…",
    });
    const withEmail = h("input", {type: "checkbox", checked: true});
    const emailRow = email
        ? h("label", {class: "check-row"}, withEmail, h("span", {}, "Send my login (", h("strong", {}, email), ") for follow ups"))
        : null;
    const err = h("div", {class: "form-error", hidden: true, role: "alert"});
    modal("Send feedback", [
        h("p", {class: "muted small"},
            "Goes to the developer with the app version and operating system. Don't include passwords."),
        text, emailRow, err,
    ], [
        {label: "Cancel", kind: "quiet"},
        {
            label: "Send", kind: "primary", action: async () => {
                err.hidden = true;
                try {
                    await ArchiveService.SubmitFeedback(text.value, !!email && withEmail.checked);
                } catch (e) {
                    err.textContent = String(e).replace(/^Error: /, "");
                    err.hidden = false;
                    return false; // keep the dialog open
                }
                modal("Thank you", [h("p", {}, "Your feedback was sent.")], [{label: "Close", kind: "primary"}]);
                return true;
            },
        },
    ]);
    setTimeout(() => text.focus(), 0);
}

// versionSlot shows the version, or what to do about an update: install an
// available one, wait for it to install, or restart into it. For a week after
// an update it also offers that update's notes, until they are opened.
function versionSlot(st: Status): HTMLElement {
    const slot = h("span", {class: "footer-item footer-version-slot"});
    const versionLink = () => h("a", {class: "footer-version", href: "#/settings/updates", title: "Updates are in Settings"},
        st.version === "dev" ? "Development build" : `Version ${st.version}`);
    let news: WhatsNew | null = null;
    let state = {configured: false, checking: false, installing: false, installed: false, info: null} as UpdateState;
    const whatsNew = (): (string | Node)[] => {
        if (!news?.show) return [];
        const from = news.from;
        return [h("button", {
            class: "link footer-whatsnew", onclick: () => {
                news = null;
                paint(state);
                void ArchiveService.DismissWhatsNew();
                showReleaseHistory(st.version, from);
            },
        }, `What's new in ${news.version}`), " · "];
    };
    const paint = (u: UpdateState) => {
        state = u;
        clear(slot);
        const v = u.info?.latest ?? "";
        if (u.installed) {
            slot.append(icon("check", "icon icon-inline"),
                h("button", {class: "footer-cta", title: `Version ${v} is installed`, onclick: () => ArchiveService.Restart()},
                    "Restart to finish updating"));
        } else if (u.installing) {
            slot.append(icon("sync", "icon icon-inline spin"), `Updating to ${v}…`);
        } else if (u.info?.available) {
            const btn = h("button", {
                class: "footer-cta", onclick: () => {
                    btn.disabled = true;
                    void ArchiveService.InstallUpdate();
                },
            }, `Update to ${v}`);
            slot.append(...whatsNew(), versionLink(), " · ", btn);
        } else {
            slot.append(...whatsNew(), versionLink());
        }
    };
    paint(state);
    void ArchiveService.GetUpdateState().then(paint);
    void ArchiveService.GetWhatsNew().then((w) => {
        news = w;
        paint(state);
    });
    const off = Events.On("update:state", (ev) => {
        if (!document.body.contains(slot)) {
            off();
            return;
        }
        paint(ev.data);
    });
    return slot;
}
