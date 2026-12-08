//@ pragma Env QS_DISABLE_FILE_WATCHER = 1
// The Silksong lock screen in Hyprland (README, Lock screen): on every screen the world painted in
// watercolor over the screen as it was, then the world, and the game's prompt, as on Plasma's
// lock screen (which paints on dark paper: KWin shows nothing of the screen once locked): the
// scene (scene/, Plasma's wallpaper) and the prompt (prompt/SilksongPrompt.qml) as they are, by URL.
// `qs -c silksong-lock` locks the session as it starts and quits once it's unlocked: modules/
// hyprland's lock-screen runs it, and hyprlock instead should it fail. Without the game's art
// (tools/extract_ui.py) it quits at once, status 2; should the prompt fail, status 3, the session
// still locked, which hyprlock takes over. Away from the desk the world is made for, lock-screen
// gives it a picture instead (SILKSONG_LOCK_PICTURE: Backdrop's), which every screen fades in
// over the screen as it was, under the same prompt.
// (The pragma: never reloaded when a file of it changes, as this folder is the repo's: a reload
// hands the lock over to a new WlSessionLock, which unlocks the session unless it's already
// locked; `held`, below, should it be reloaded anyway.)
import QtQuick
import Quickshell
import Quickshell.Io
import Quickshell.Services.UPower
import Quickshell.Wayland

ShellRoot {
    id: shell

    readonly property url dataDir: "file://" + (Quickshell.env("XDG_DATA_HOME") || Quickshell.env("HOME") + "/.local/share") + "/silksong-wallpaper"
    readonly property url uiDir: dataDir + "/ui/"
    // The prompt needs a Kit.qml of this version (tools/extract_ui.py's KIT_VERSION) or later.
    readonly property int kitVersion: 2
    property QtObject kit: null
    // The picture shown in place of the world (no world then, nor Hornet's day planned).
    readonly property string pictureFile: Quickshell.env("SILKSONG_LOCK_PICTURE") ?? ""
    readonly property url picture: pictureFile !== "" ? "file://" + pictureFile : ""

    // The screens as the scene reads them, as Plasma's: Qt's, in the sizes KWin gives them, the
    // EDID's detailed timing's millimetres (476 by 268), which tools/derive.py made this desk's views
    // for. Hyprland gives the EDID's whole centimetres instead (480 by 270): the world would be laid
    // out a little wider, and each screen, its own view not found, would read the tiles it shows,
    // many times the work. The dev rigs' outputs have no size at all: SILKSONG_DESK gives them the
    // desk's, left to right ("DP-3:476x268,…"), names included, which the views go by.
    readonly property var desk: (Quickshell.env("SILKSONG_DESK") ?? "").split(",").filter(s => s !== "").map(s => {
        const [name, mm] = s.split(":");
        const [w, h] = mm.split("x").map(Number);
        return { name: name, w: w, h: h };
    })
    // The EDID's sizes by output, read as the lock screen starts (edid below); the scene is made once
    // they're in, or without them a moment on (sized).
    property var edidMm: ({})
    property bool sized: desk.length > 0
    // QScreen::physicalDotsPerInch() / 25.4, as Qt works it out (tools/desk.js)
    function density(s, mm) {
        return (s.height / mm.h + s.width / mm.w) * 12.7 / 25.4;
    }
    readonly property var screens: {
        const qt = Array.from(Qt.application.screens);
        const standIn = (s, name, mm) => ({
            name: name,
            virtualX: s.virtualX,
            virtualY: s.virtualY,
            width: s.width,
            height: s.height,
            pixelDensity: mm ? density(s, mm) : s.pixelDensity
        });
        if (desk.length === 0) {
            return qt.map(s => standIn(s, s.name, edidMm[s.name]));
        }
        return qt.sort((a, b) => a.virtualX - b.virtualX).map((s, i) => standIn(s, desk[i]?.name ?? s.name, desk[i]));
    }
    Process {
        id: edid

        running: shell.desk.length === 0
        // Each connected output's first detailed timing: its pixel clock, then its image size in mm.
        command: ["sh", "-c", "for f in /sys/class/drm/card*-*/edid; do set -- $(od -An -tu1 -j54 -N15 \"$f\" 2>/dev/null); [ $# -eq 15 ] && [ $(($1 + $2)) -gt 0 ] || continue; n=${f%/edid}; n=${n##*/}; echo \"${n#card*-} $((${13} + ((${15} >> 4) << 8))) $((${14} + ((${15} & 15) << 8)))\"; done"]
        stdout: StdioCollector {
            onStreamFinished: {
                if (shell.sized) {
                    return;
                }
                const sizes = {};
                for (const line of text.split("\n")) {
                    const [name, w, h] = line.trim().split(" ");
                    if (name && Number(w) > 0 && Number(h) > 0) {
                        sizes[name] = { w: Number(w), h: Number(h) };
                    }
                }
                console.info("Silksong lock screen: sizes from the EDID:", Object.keys(sizes).map(n => `${n} ${sizes[n].w}×${sizes[n].h} mm`).join(", ") || "none");
                shell.edidMm = sizes;
                shell.sized = true;
            }
        }
    }
    Timer {
        interval: 300
        running: !shell.sized
        onTriggered: shell.sized = true
    }
    function nameOf(screen) {
        if (desk.length === 0) {
            return screen?.name ?? "";
        }
        const i = Array.from(Qt.application.screens).sort((a, b) => a.virtualX - b.virtualX).findIndex(s => s.name === screen?.name);
        return desk[i]?.name ?? screen?.name ?? "";
    }

    Locker {
        id: auth

        onUnlocked: {
            shell.unlocking = true;
            held.locked = false;
            lock.locked = false;
            shell.quitWith(0);
        }
    }
    // Quits with this status in a moment: for the compositor to hear an unlock first, and as
    // Quickshell only hears Qt.exit() once the shell is loaded.
    function quitWith(status) {
        quit.status = status;
        quit.start();
    }
    Timer {
        id: quit
        property int status: 0
        interval: 100
        onTriggered: Qt.exit(status)
    }

    // The screens as they were, for the paintings to start over (LockSurface.qml, Painting.qml bare):
    // captured just before locking, each from an overlay of its own that shows nothing and lets
    // every click through, and copied at once to an image in memory, which the lock surface of
    // that screen shows; the capture itself, and its overlay, are let go then. (Moving the capture
    // itself onto its lock surface put it on the wrong screen: Quickshell gives a lock surface its
    // screen after making it, and a capture can only be in one place.) The images are let go once
    // every painting has washed away. Without them all within 400 ms, the screens start on the dark
    // paper; and at once on it when locking for sleep (lock-screen's SILKSONG_LOCK_SLEEP), as the
    // machine sleeps as soon as it's locked, and wakes to the brush where it was, the screens as
    // they were shown where it hasn't been.
    readonly property bool forSleep: Quickshell.env("SILKSONG_LOCK_SLEEP") === "1"
    property var captureScreens: []
    property bool capturing: true
    onCapturingChanged: {
        if (!capturing) {
            grabs = ({});
            console.info("Silksong lock screen: the screens as they were, let go");
            if (dayPlanner) { // (below)
                dayPlanner.destroy();
                dayPlanner = null;
            }
        }
    }
    // Each screen's image, by name (ItemGrabResults, kept while they're shown).
    property var grabs: ({})
    function grabbed(name, result) {
        const g = Object.assign({}, grabs);
        g[name] = result;
        grabs = g;
    }
    readonly property bool captured: captureScreens.length > 0 && captureScreens.every(s => grabs[s.name] !== undefined)
    function captureOf(screen) {
        return shell.capturing ? grabs[screen?.name ?? ""]?.url ?? "" : "";
    }
    Variants {
        id: overlays

        model: shell.capturing && !shell.forSleep && !shell.captured && !lock.locked ? shell.captureScreens : []

        PanelWindow {
            id: overlay

            required property var modelData

            screen: modelData
            color: "transparent"
            mask: Region {}
            exclusionMode: ExclusionMode.Ignore
            anchors {
                top: true
                bottom: true
                left: true
                right: true
            }
            WlrLayershell.layer: WlrLayer.Overlay
            WlrLayershell.namespace: "silksong-lock-capture"

            ScreencopyView {
                id: view
                anchors.fill: parent
                captureSource: overlay.modelData
                live: false
                opacity: 0
                onHasContentChanged: {
                    if (hasContent) {
                        const name = overlay.modelData.name;
                        grabToImage(result => shell.grabbed(name, result));
                    }
                }
            }
        }
    }
    Timer {
        id: captureFor
        interval: 400
        onTriggered: shell.lockNow()
    }
    onCapturedChanged: if (captured) lockNow()
    // Locks once, for good: only the password unlocks (auth), never a change of what's above.
    property bool unlocking: false
    function lockNow() {
        if (kit !== null && !unlocking && !lock.locked) {
            held.locked = true;
            lock.locked = true;
        }
    }
    // Every screen's painting has washed away, or it's been long enough.
    property int paintingsGone: 0
    onPaintingsGoneChanged: if (paintingsGone >= captureScreens.length) capturing = false
    Timer {
        interval: 20000
        running: lock.locked
        onTriggered: shell.capturing = false
    }

    // Should the config be reloaded all the same (Quickshell.reload()): the new WlSessionLock
    // takes the old one's lock, as ShellRoot pairs the old and new objects by their place, and
    // keeps it only if it's locked by then. Its value is back first, as it comes right before.
    PersistentProperties {
        id: held

        reloadableId: "held"
        property bool locked: false
        onReloaded: if (locked) lock.locked = true
    }
    WlSessionLock {
        id: lock

        locked: false
        // Every screen shows its surface: lock-screen waits for this before it leaves the lock to it.
        onSecureChanged: if (secure) marker.running = true

        WlSessionLockSurface {
            id: surface

            color: "black"

            LockSurface {
                anchors.fill: parent
                screens: shell.screens
                sized: shell.sized
                screenName: shell.nameOf(surface.screen)
                dataDir: shell.dataDir
                kit: shell.kit
                art: shell.uiDir
                locker: auth
                capture: shell.captureOf(surface.screen)
                picture: shell.picture
                planned: shell.planned
                paused: shell.onBattery
                onPaintingGone: shell.paintingsGone++
                onBroken: shell.quitWith(3)
            }
        }
    }
    Process {
        id: marker
        command: ["touch", (Quickshell.env("XDG_RUNTIME_DIR") || "/tmp") + "/silksong-lock.locked"]
    }

    Component.onCompleted: {
        const component = Qt.createComponent(uiDir + "Kit.qml");
        const made = component.status === Component.Ready ? component.createObject(shell) : null;
        if (!made || !(made.version >= kitVersion)) {
            console.warn("Silksong lock screen: no game's art, or from an older tools/extract_ui.py; run it again");
            quitWith(2);
            return;
        }
        captureScreens = Array.from(Quickshell.screens);
        kit = made;
        if (forSleep) {
            console.info("Silksong lock screen: locking for sleep, on the dark paper");
            lockNow();
        } else {
            captureFor.start();
        }
        if (pictureFile === "") {
            planDay();
        } else {
            console.info("Silksong lock screen: a picture in place of the world:", pictureFile);
        }
    }

    // Hornet's day, planned on a worker thread (scene/DayPlanner.qml) from the moment the lock
    // screen starts, while the screens are captured and the paintings shown, for every screen's
    // world to take (LockSurface.qml, WorldScene's planned): the world is then in about 0.45 s
    // after the paintings show, rather than a second, a little sooner than the brush is done.
    // Let go once every painting has washed away.
    property QtObject dayPlanner: null
    property Component dayPlannerType: null // (kept while it's compiled)
    function planDay() {
        dayPlannerType = Qt.createComponent("file://" + Quickshell.shellPath("scene/DayPlanner.qml"), Component.Asynchronous);
        const make = () => {
            if (dayPlannerType?.status === Component.Ready && !dayPlanner && capturing) {
                dayPlanner = dayPlannerType.createObject(shell, { dataDir: shell.dataDir });
            } else if (dayPlannerType?.status === Component.Error) {
                console.warn("Silksong lock screen: no day planner:", dayPlannerType.errorString());
            }
        };
        dayPlannerType.statusChanged.connect(make);
        make();
    }
    // (undefined without a planner: the screens plan the day themselves)
    readonly property var planned: dayPlanner ? dayPlanner.planned : dayPlannerType?.status === Component.Error ? undefined : null

    // On battery the worlds stand still (LockSurface's paused): the moment the lock screen came
    // at, painted and washed in as ever, then still until it's on the charger again, when they go
    // on from the moment it is. Running, they take 40% of a core and a quarter of the GPU for as
    // long as it's locked (tools/lockbench.sh). The dev rigs say which with SILKSONG_LOCK_POWER
    // (battery or ac).
    readonly property string devPower: Quickshell.env("HYPR_DEV") ? (Quickshell.env("SILKSONG_LOCK_POWER") ?? "") : ""
    readonly property bool onBattery: devPower !== "" ? devPower === "battery" : UPower.onBattery
}
