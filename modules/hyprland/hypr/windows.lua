-- Windows: the scrolling layout everywhere (docs/hyprland.md: columns as
-- wide as the screen, the terminal half as wide), and where some apps go.

hl.config({
    general = {
        layout = "scrolling",
    },
    scrolling = {
        column_width = 1.0,
        fullscreen_on_one_column = true,
    },
    decoration = {
        dim_special = 0, -- Spotify's scratchpad leaves Discord's left side in view
    },
    misc = {
        focus_on_activate = true,
    },
})

hl.window_rule({ name = "terminal-half", match = { class = [[^com\.mitchellh\.ghostty$]] }, scrolling_width = 0.5 })

-- The windows Brave's extensions open (Bitwarden's popout, its passkey and
-- unlock prompts) float, centred, at the size they ask for. Their class is
-- the extension's id, crx_<id> under XWayland, brave-<id>-Default under
-- Wayland (a rule's regex matches the whole class), as a web app's is its
-- own: those tile (Teams, below; the later rule wins). A website's popup (a
-- sign-in) can't be told from Brave's other windows: it tiles.
hl.window_rule({
    name = "extension-popups",
    match = { class = "^(crx_|brave-)[a-p]{32}(-.*)?$" },
    float = true,
    center = true,
})

-- The middle screen's workspace: Discord, and Teams (Brave's web app, two
-- installs of it), tiled.
hl.window_rule({ name = "comms-discord", match = { class = "^discord$" }, workspace = "name:comms silent" })
hl.window_rule({
    name = "comms-teams",
    match = { class = "^(crx_|brave-)(ompifgpmddkgmclendfeacglnodjjndh|cifhbcnohmdccbgoicgdjpfamggdegmo)(-.*)?$" },
    workspace = "name:comms silent",
    tile = true,
})

-- Spotify's scratchpad: grid.lua (Spotify names its window too late for a
-- rule).

-- Dialogs and picture-in-picture float (Omarchy's default/hypr/apps/).
hl.window_rule({ name = "pip", match = { title = "^Picture.in.[Pp]icture$" }, float = true, pin = true, keep_aspect_ratio = true })
hl.window_rule({ name = "dialogs", match = { modal = true }, float = true })

-- A screenshot pinned from LumineCapture's editor (Ctrl+P): above the windows,
-- on every desktop.
hl.window_rule({ name = "lumine-pin", match = { class = "^lumine-pin$" }, float = true, pin = true })

-- Qrca, the QR code scanner (the network popup's button: a Wi-Fi's code to
-- join it): a camera's view, floating, on the laptop's screen, by its camera
-- and the bar it was opened from.
hl.window_rule({
    name = "qrca",
    match = { class = "^org\\.kde\\.qrca(\\.wifi)?$" },
    float = true,
    size = "720 600",
    center = true,
    monitor = require("monitors").laptop,
})
