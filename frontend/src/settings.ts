import {Browser, Events} from "@wailsio/runtime";
import {ArchiveService, type Settings, type UpdateState} from "../bindings/enrollsy-archive";
import {clear, h, icon, type Kid} from "./dom";
import {appHeader, confirmLogout, errorBox, EXIF_HELP, JSON_HELP, schoolBadge, segmented, toggle, modal, showReleaseHistory, TELEMETRY_HELP, whatsNewLink} from "./chrome";
import {relativeTime} from "./format";
import {applyTheme, currentTheme, type Theme} from "./theme";
import {startSync, syncState} from "./children";
import type {Ctx} from "./main";
import {appFooter} from "./footer";

const INTERVALS: [number, string][] = [
    [0, "Off (only when I click)"], [3, "Every 3 hours"], [6, "Every 6 hours"], [12, "Every 12 hours"], [24, "Once a day"],
];

// The settings screen: everything from setup can be changed here without
// logging out, except the school (which needs a fresh setup).
export function renderSettings(root: HTMLElement, ctx: Ctx) {
    const body = h("div", {class: "settings"}, h("p", {class: "muted"}, "Loading settings…"));
    root.append(
        appHeader(ctx.status, () => ctx.go("#/")),
        h("main", {class: "page page-narrow"},
            h("a", {class: "back", href: "#/"}, icon("back"), "All children"),
            h("h1", {}, "Settings"), body),
        appFooter(ctx.status));

    ArchiveService.GetSettings().then((s) => {
        if (!s) return;
        clear(body);
        paint(body, s, ctx);
        scrollToSection();
    }).catch((e) => {
        clear(body);
        body.appendChild(errorBox(String(e)));
    });
}

// section is one card of the settings page. Its id is "settings-" plus the
// title's first word, so #/settings/<word> (e.g. #/settings/updates) scrolls
// to it.
function section(title: string, ...kids: Kid[]): HTMLElement {
    const id = "settings-" + title.split(" ")[0].toLowerCase();
    return h("section", {class: "settings-card", id}, h("h2", {}, title), kids);
}

// scrollToSection brings the card named in the address into view, briefly
// highlighted.
function scrollToSection() {
    const word = location.hash.split("/")[2];
    const el = word ? document.getElementById(`settings-${word}`) : null;
    if (!el) return;
    el.scrollIntoView({block: "start"});
    el.classList.add("flash");
    window.setTimeout(() => el.classList.remove("flash"), 1500);
}

function paint(body: HTMLElement, s: Settings, ctx: Ctx) {
    const err = h("div", {class: "form-error", hidden: true, role: "alert"});

    // Account
    const signInForm = h("div", {class: "inline-form", hidden: true});
    const email = h("input", {type: "email", class: "input", value: s.email, autocomplete: "username"});
    const pw = h("input", {type: "password", class: "input", autocomplete: "current-password", placeholder: "Password"});
    const signErr = h("div", {class: "form-error", hidden: true});
    const signBtn = h("button", {
        class: "btn btn-primary", onclick: async () => {
            signErr.hidden = true;
            signBtn.disabled = true;
            try {
                await ArchiveService.ChangeSignIn(email.value.trim(), pw.value);
                await ctx.reload();
            } catch (e) {
                signErr.textContent = String(e).replace(/^Error: /, "");
                signErr.hidden = false;
                signBtn.disabled = false;
            }
        },
    }, "Save sign-in");
    signInForm.append(
        h("label", {class: "field"}, h("span", {}, "Email"), email),
        h("label", {class: "field"}, h("span", {}, "Password"), pw),
        signErr,
        h("div", {class: "row-actions"},
            h("button", {class: "btn btn-quiet", onclick: () => signInForm.hidden = true}, "Cancel"), signBtn));

    const account = section("Account",
        h("div", {class: "account-row"},
            schoolBadge(s.schoolName, ctx.status.schoolLogo, true),
            h("div", {class: "grow"},
                h("div", {class: "strong"}, s.schoolName),
                h("div", {class: "muted small"}, "Signed in as ", h("strong", {}, s.email))),
            h("button", {class: "btn btn-quiet", onclick: () => signInForm.hidden = !signInForm.hidden}, "Change sign-in"),
            h("button", {class: "btn btn-quiet", onclick: () => confirmLogout(ctx.status, () => ctx.go("#/"))}, icon("logout"), "Log out")),
        signInForm,
        h("p", {class: "muted small"}, "To archive from a different school, log out and set up again."));

    // Appearance (applies at once)
    const appearance = section("Appearance",
        h("div", {class: "setting-row"},
            h("span", {class: "toggle-label"}, "Theme"),
            segmented<Theme>([
                {value: "system", label: "System", ic: "monitor"},
                {value: "light", label: "Light", ic: "sun"},
                {value: "dark", label: "Dark", ic: "moon"},
            ], currentTheme(), (t) => {
                applyTheme(t, true);
                s.theme = t;
            })));

    // Children
    const kids = h("div", {class: "child-pick-list"});
    for (const c of s.children ?? []) {
        const box = h("input", {type: "checkbox", checked: c.selected, onchange: () => c.selected = box.checked});
        kids.appendChild(h("label", {class: "child-pick"}, box,
            h("div", {class: "avatar"}, (c.firstName[0] ?? "?").toUpperCase()),
            h("div", {class: "child-pick-text"},
                h("div", {class: "child-pick-name"}, c.firstName, " ", c.lastName),
                h("div", {class: "muted small"}, c.selected ? `Archived in “${c.folder}”` : `Would be saved in “${c.folder}”`))));
    }
    const children = section("Children",
        h("p", {class: "muted small"}, "Untick a child to stop archiving them. Their folder and everything in it stays."),
        s.childrenError ? errorBox(s.childrenError) : null, kids);

    // Archive
    const path = h("span", {}, s.archiveDir);
    const archive = section("Archive",
        h("div", {class: "input-row"},
            h("div", {class: "path"}, icon("folder"), path),
            h("button", {
                class: "btn btn-secondary", onclick: async () => {
                    const dir = await ArchiveService.ChooseFolder(s.archiveDir);
                    if (dir) {
                        s.archiveDir = dir;
                        path.textContent = dir;
                    }
                },
            }, "Choose…")),
        h("p", {class: "muted small"}, "Choosing another folder points the app there; nothing is moved or deleted."),
        h("div", {class: "options"},
            toggle("Add photo details to the files", EXIF_HELP + " Turning it on also updates photos already archived.", s.writeExif, (on) => s.writeExif = on),
            toggle("Save the raw post data (.json) next to photos", JSON_HELP, s.saveRawJson, (on) => s.saveRawJson = on)));

    // Automatic checks
    const interval = h("select", {
        class: "input select", onchange: () => s.autoSyncHours = Number(interval.value),
    }, INTERVALS.map(([v, label]) => h("option", {value: String(v), selected: v === s.autoSyncHours}, label)));
    if (!INTERVALS.some(([v]) => v === s.autoSyncHours)) {
        interval.appendChild(h("option", {value: String(s.autoSyncHours), selected: true}, `Every ${s.autoSyncHours} hours`));
    }
    const auto = section("Checking for new posts",
        h("label", {class: "setting-row"}, h("span", {class: "toggle-label"}, "Check automatically"), interval),
        h("div", {class: "options"},
            toggle("Notify me about new photos", "Shows a notification when a check finds new photos or videos.", s.notify, (on) => s.notify = on),
            toggle("Start when I sign in to my computer", "Runs quietly in the system tray, so checks and notifications keep happening with the window closed.", s.startAtLogin, (on) => s.startAtLogin = on)));

    // Updates
    const upStatus = h("div", {class: "muted small"});
    const checkBtn = h("button", {class: "btn btn-quiet", onclick: () => void ArchiveService.CheckForUpdate()}, icon("sync"), "Check for updates");
    const paintUpdate = (u: UpdateState) => {
        checkBtn.disabled = !u.configured || u.checking || u.installing;
        clear(upStatus);
        if (!u.configured) {
            upStatus.textContent = "This copy wasn't built as a GitHub release, so it can't update itself.";
        } else if (u.checking) {
            upStatus.textContent = "Checking…";
        } else if (u.error) {
            upStatus.textContent = `Couldn't check: ${u.error}`;
        } else if (u.installed) {
            upStatus.append(`Version ${u.info?.latest} is installed. `,
                h("button", {class: "link", onclick: () => ArchiveService.Restart()}, "Restart now"), " · ", whatsNewLink(u.info, "link") ?? "");
        } else if (u.info?.available) {
            const install = h("button", {
                class: "link", onclick: () => {
                    install.disabled = true;
                    void ArchiveService.InstallUpdate();
                },
            }, "Install it");
            upStatus.append(`Version ${u.info.latest} is available. `, install, " · ", whatsNewLink(u.info, "link") ?? "");
        } else if (u.checkedAt) {
            upStatus.textContent = `You have the latest version (checked ${relativeTime(u.checkedAt)}).`;
        }
    };
    paintUpdate(s.update);
    const off = Events.On("update:state", (ev) => {
        if (!document.body.contains(upStatus)) {
            off();
            return;
        }
        paintUpdate(ev.data);
    });
    const updates = section("Updates",
        h("div", {class: "setting-row"},
            h("div", {},
                h("div", {class: "toggle-label"}, "Version ", s.version,
                    s.repoUrl ? h("button", {class: "link repo-link", title: s.repoUrl, onclick: () => Browser.OpenURL(s.repoUrl)},
                        icon("open", "icon icon-inline"), "GitHub") : null,
                    s.update.configured ? h("button", {class: "link repo-link", onclick: () => showReleaseHistory(s.version)},
                        icon("note", "icon icon-inline"), "Release notes") : null),
                upStatus),
            checkBtn),
        h("div", {class: "options"},
            toggle("Install updates automatically", "Checks once a day. New versions are used the next time the app starts.", s.autoUpdate, (on) => s.autoUpdate = on)));

    // Privacy
    const privacy = section("Privacy",
        h("div", {class: "options"},
            toggle("Share anonymous usage data", TELEMETRY_HELP + " It helps find problems, such as Enrollsy changing something that breaks syncing.",
                s.telemetry, (on) => s.telemetry = on)),
        h("button", {
            class: "btn btn-quiet btn-sm", onclick: async () => {
                let text: string;
                try {
                    text = await ArchiveService.UsageReportPreview();
                } catch (e) {
                    text = String(e);
                }
                modal("What's sent", [
                    h("p", {class: "muted small"}, s.telemetry
                        ? "This is today's report, sent at most once a day. The same report was sent once when setup finished, with how long setup took (a range) and whether the school was found from a link or by name. Your rough location is worked out from the connection by the analytics service; your IP address isn't stored."
                        : "Usage data is off, so nothing is sent. This is what would be sent if it were on."),
                    h("pre", {class: "report-preview"}, text),
                ], [{label: "Close", kind: "primary"}]);
            },
        }, "Show what's sent"));

    // Save
    const saveBtn = h("button", {
        class: "btn btn-primary", onclick: async () => {
            err.hidden = true;
            saveBtn.disabled = true;
            try {
                s.theme = currentTheme();
                const res = await ArchiveService.SaveSettings(s);
                await ctx.reload();
                if (res?.syncNow && !syncState.running) void startSync();
                if (location.hash.startsWith("#/settings")) ctx.go("#/");
            } catch (e) {
                err.textContent = String(e).replace(/^Error: /, "");
                err.hidden = false;
                saveBtn.disabled = false;
            }
        },
    }, "Save changes");

    body.append(account, appearance, children, archive, auto, updates, privacy,
        h("div", {class: "save-bar"}, err,
            h("a", {class: "btn btn-quiet", href: "#/"}, "Cancel"), saveBtn));
}
