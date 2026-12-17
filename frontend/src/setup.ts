import {ArchiveService, type SetupChild} from "../bindings/enrollsy-archive";
import type {School} from "../bindings/enrollsy-archive/internal/enrollsy";
import {clear, h, icon, type Kid} from "./dom";
import {plural} from "./format";
import {EXIF_HELP, JSON_HELP, TELEMETRY_HELP, schoolBadge, toggle} from "./chrome";
import {currentTheme} from "./theme";

const STEPS = ["School", "Sign in", "Archive folder", "Children"];

interface State {
    writeExif: boolean;
    saveRawJson: boolean;
    startAtLogin: boolean;
    telemetry: boolean;
    step: number;
    schoolInput: string;
    school: School | null;
    email: string;
    childCount: number;
    archiveDir: string;
    children: SetupChild[];
    selected: Set<string>;
}

// The first-run wizard: school, sign in, archive folder, children.
export function renderSetup(root: HTMLElement, done: () => void) {
    const st: State = {
        writeExif: true, saveRawJson: false, startAtLogin: true, telemetry: true,
        step: 0, schoolInput: "", school: null, email: "", childCount: 0,
        archiveDir: "", children: [], selected: new Set(),
    };
    const body = h("div", {class: "wizard-body"});
    const stepper = h("ol", {class: "stepper"});
    root.appendChild(h("main", {class: "wizard"},
        h("div", {class: "wizard-intro"},
            h("div", {class: "brand brand-large"}, h("img", {class: "brand-mark", src: "/favicon.svg", alt: ""}), "Enrollsy Archive"),
            h("p", {class: "muted"}, "Keep your own copy of every photo, video and note your child's school posts on Enrollsy.")),
        h("div", {class: "wizard-card"}, stepper, body)));

    const show = (step: number) => {
        st.step = step;
        clear(stepper);
        STEPS.forEach((name, i) => stepper.appendChild(
            h("li", {class: i < step ? "done" : i === step ? "current" : ""},
                h("span", {class: "step-num"}, i < step ? icon("check") : String(i + 1)), name)));
        clear(body);
        [stepSchool, stepSignIn, stepFolder, stepChildren][step]();
    };

    const error = () => h("div", {class: "form-error", hidden: true, role: "alert"});
    const fail = (el: HTMLElement, e: unknown) => {
        el.textContent = String(e).replace(/^Error: /, "");
        el.hidden = false;
    };
    const busy = (btn: HTMLButtonElement, on: boolean, label: string) => {
        btn.disabled = on;
        btn.textContent = on ? label : btn.dataset.label ?? btn.textContent ?? "";
    };
    const button = (label: string, kind: string, onclick: () => void, extra: Record<string, unknown> = {}) =>
        h("button", {class: `btn btn-${kind}`, "data-label": label, onclick, ...extra}, label);
    const actions = (...kids: Kid[]) => h("div", {class: "wizard-actions"}, kids);

    // 1. School
    function stepSchool() {
        const input = h("input", {
            type: "text", class: "input", value: st.schoolInput, autofocus: true,
            placeholder: "app.enrollsy.com/sign-in/your-school, or the school's name",
        });
        const err = error();
        const found = h("div");
        const next = button("Continue", "primary", () => show(1), {disabled: !st.school});
        const find = button("Find school", "secondary", async () => {
            st.schoolInput = input.value.trim();
            if (!st.schoolInput) return;
            err.hidden = true;
            busy(find, true, "Looking…");
            try {
                st.school = await ArchiveService.FindSchool(st.schoolInput);
                renderFound();
            } catch (e) {
                st.school = null;
                renderFound();
                fail(err, e);
            } finally {
                busy(find, false, "");
            }
        });
        const renderFound = () => {
            clear(found);
            next.disabled = !st.school;
            if (st.school) {
                found.appendChild(h("div", {class: "school-found"},
                    schoolBadge(st.school.name, st.school.logoUrl, true),
                    h("div", {},
                        h("div", {class: "school-found-name"}, st.school.name),
                        h("div", {class: "muted small"}, "app.enrollsy.com/sign-in/", st.school.slug)),
                    h("span", {class: "pill pill-ok"}, icon("check"), "Found")));
            }
        };
        input.addEventListener("keydown", (e) => {
            if (e.key === "Enter") find.click();
        });
        input.addEventListener("input", () => {
            if (st.school && input.value.trim() !== st.schoolInput) {
                st.school = null;
                renderFound();
            }
        });
        renderFound();
        body.append(
            h("h2", {}, "Which school?"),
            h("p", {class: "muted"}, "Paste the address of your school's Enrollsy sign-in page or parent portal, or type the school's name."),
            h("div", {class: "input-row"}, input, find), err, found,
            actions(h("span"), next));
    }

    // 2. Sign in
    function stepSignIn() {
        const email = h("input", {type: "email", class: "input", value: st.email, autocomplete: "username", autofocus: true});
        const pw = h("input", {type: "password", class: "input", autocomplete: "current-password"});
        const err = error();
        const go = button("Sign in", "primary", async () => {
            if (!email.value.trim() || !pw.value) {
                fail(err, "Enter your email and password.");
                return;
            }
            err.hidden = true;
            busy(go, true, "Signing in…");
            try {
                st.email = email.value.trim();
                st.childCount = await ArchiveService.SignIn(st.school!, st.email, pw.value);
                if (!st.archiveDir) st.archiveDir = await ArchiveService.DefaultArchiveDir();
                show(2);
            } catch (e) {
                fail(err, e);
                busy(go, false, "");
            }
        });
        pw.addEventListener("keydown", (e) => {
            if (e.key === "Enter") go.click();
        });
        body.append(
            h("h2", {}, "Sign in to ", st.school?.name ?? "your school"),
            h("p", {class: "muted"}, "Use the email and password you use for the Enrollsy parent portal."),
            h("label", {class: "field"}, h("span", {}, "Email"), email),
            h("label", {class: "field"}, h("span", {}, "Password"), pw),
            h("p", {class: "muted small"}, icon("check", "icon icon-inline"),
                "Your password is kept in your computer's keychain and is only ever sent to Enrollsy."),
            err,
            actions(button("Back", "quiet", () => show(0)), go));
    }

    // 3. Archive folder
    function stepFolder() {
        const path = h("div", {class: "path"}, icon("folder"), h("span", {}, st.archiveDir));
        const err = error();
        const choose = button("Choose…", "secondary", async () => {
            try {
                const dir = await ArchiveService.ChooseFolder(st.archiveDir);
                if (dir) {
                    st.archiveDir = dir;
                    (path.lastChild as HTMLElement).textContent = dir;
                }
            } catch (e) {
                fail(err, e);
            }
        });
        const next = button("Continue", "primary", async () => {
            busy(next, true, "Checking…");
            try {
                st.children = await ArchiveService.SetupChildren(st.archiveDir) ?? [];
                st.selected = new Set(st.children.map((c) => c.enrollmentId));
                show(3);
            } catch (e) {
                fail(err, e);
                busy(next, false, "");
            }
        });
        body.append(
            h("h2", {}, "Where should the archive go?"),
            h("p", {class: "muted"}, "Each child gets a folder here, with photos and videos sorted by month and a readable timeline. If you already have an archive, choose its folder and the app will carry on from it."),
            h("div", {class: "input-row"}, path, choose),
            h("div", {class: "options"},
                toggle("Add photo details to the files", EXIF_HELP, st.writeExif, (on) => st.writeExif = on),
                toggle("Save the raw post data (.json) next to photos", JSON_HELP, st.saveRawJson, (on) => st.saveRawJson = on)),
            err,
            actions(button("Back", "quiet", () => show(1)), next));
    }

    // 4. Children
    function stepChildren() {
        const err = error();
        const finish = button("Finish setup", "primary", async () => {
            busy(finish, true, "Saving…");
            try {
                await ArchiveService.FinishSetup({
                    archiveDir: st.archiveDir, enrollmentIds: [...st.selected], writeExif: st.writeExif,
                    saveRawJson: st.saveRawJson, startAtLogin: st.startAtLogin, telemetry: st.telemetry, theme: currentTheme(),
                });
                done();
            } catch (e) {
                fail(err, e);
                busy(finish, false, "");
            }
        }, {disabled: st.selected.size === 0});
        const list = h("div", {class: "child-pick-list"});
        for (const c of st.children) {
            const box = h("input", {
                type: "checkbox", checked: st.selected.has(c.enrollmentId), onchange: () => {
                    if (box.checked) st.selected.add(c.enrollmentId);
                    else st.selected.delete(c.enrollmentId);
                    finish.disabled = st.selected.size === 0;
                },
            });
            list.appendChild(h("label", {class: "child-pick"}, box,
                h("div", {class: "avatar"}, (c.firstName[0] ?? "?").toUpperCase()),
                h("div", {class: "child-pick-text"},
                    h("div", {class: "child-pick-name"}, c.firstName, " ", c.lastName),
                    h("div", {class: "muted small"}, c.existingPosts > 0
                        ? `Already archived: ${plural(c.existingPosts, "post")} in “${c.folder}”. New posts will be added.`
                        : `Will be saved in the “${c.folder}” folder.`))));
        }
        body.append(
            h("h2", {}, "Which children should be archived?"),
            h("p", {class: "muted"}, st.children.length
                ? `We found ${plural(st.children.length, "child", "children")} enrolled at ${st.school?.name ?? "the school"}.`
                : "No enrolled children were found for this account."),
            list,
            h("div", {class: "options"},
                toggle("Start when I sign in to my computer", "Runs quietly in the system tray, checks for new posts every 6 hours and lets you know when new photos arrive. You can change this in Settings.",
                    st.startAtLogin, (on) => st.startAtLogin = on),
                toggle("Share anonymous usage data", TELEMETRY_HELP + " You can see exactly what's sent, or turn it off, in Settings.",
                    st.telemetry, (on) => st.telemetry = on)),
            err,
            h("p", {class: "muted small"}, "After setup the app downloads everything posted so far. That can take a while the first time."),
            actions(button("Back", "quiet", () => show(2)), finish));
    }

    show(0);
}
