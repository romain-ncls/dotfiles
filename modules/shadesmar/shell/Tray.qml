// The tray (KDE Connect, Discord…): a click activates, a right click (or an
// item that only has a menu) opens its menu, the middle click is the item's
// other action, scrolling goes to the item.
//
// A line icon shows in the text's color, as the bar's (nalthis's,
// Lucide's): for the apps we know, one of nalthis's (KDE Connect's phone,
// Spotify's note: drawn as the bar's) or ours (icons/: Lucide's), else the
// app's own monochrome one (its theme's "-symbolic"); one that asks for
// attention is in the accent's color. Any other is the app's picture, in
// its colors: they say something (Discord's red slash, muted; fabrial's
// fork, grey, blue or amber by what it does), which a silhouette lost.
import QtQuick
import QtQuick.Effects
import Quickshell
import Quickshell.Services.SystemTray
import Quickshell.Widgets

Row {
    id: tray

    required property var window
    spacing: 6

    // by the item's id: a theme icon's name (nalthis draws it, as the
    // bar's), else ours (icons/)
    readonly property var themed: ({
            "KDE Connect Indicator": "kdeconnect-tray",
            "spotify-client": "folder-music"
        })
    readonly property var ours: ({
            "Easy Effects": "sliders-vertical"
        })

    // the line icon to draw in the text's color, "" for none
    function line(item) {
        const named = themed[item.id]
        if (named)
            return Quickshell.iconPath(named)
        const mine = ours[item.id]
        if (mine)
            return Qt.resolvedUrl(`icons/${mine}.svg`)
        // image://icon/NAME, maybe ?path=… after it
        const icon = String(item.icon)
        if (!icon.startsWith("image://icon/"))
            return ""
        const name = icon.slice(13).split("?")[0]
        return name.endsWith("-symbolic") ? icon : Quickshell.iconPath(name + "-symbolic", true)
    }

    Repeater {
        model: SystemTray.items.values

        BarItem {
            id: button

            required property var modelData
            readonly property string line: tray.line(modelData)

            bar: tray.window
            implicitWidth: Theme.icon + 14
            buttons: Qt.LeftButton | Qt.RightButton | Qt.MiddleButton
            onClicked: event => {
                const item = button.modelData
                if (event.button === Qt.RightButton || (item.onlyMenu && item.hasMenu)) {
                    const p = button.mapToItem(null, 0, 0)
                    item.display(tray.window, p.x, p.y)
                } else if (event.button === Qt.MiddleButton) {
                    item.secondaryActivate()
                } else {
                    item.activate()
                }
            }
            onWheeled: wheel => button.modelData.scroll(wheel.angleDelta.y, false)

            IconImage {
                id: raw

                anchors.centerIn: parent
                implicitSize: Theme.icon
                source: button.line || button.modelData.icon
                visible: button.line === ""
            }

            // a line icon: white, then the color
            MultiEffect {
                anchors.fill: raw
                source: raw
                visible: button.line !== ""
                brightness: 1
                colorization: 1
                colorizationColor: button.modelData.status === Status.NeedsAttention ? Theme.accent : Theme.text
            }
        }
    }
}
