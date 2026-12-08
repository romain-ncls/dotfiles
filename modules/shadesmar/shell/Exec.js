// Commands started through Hyprland rather than as the shell's children (they
// outlive it, with the session's environment): `hyprctl eval` of hl.exec_cmd,
// which runs the command line with sh -c. The line goes in a Lua long string
// whose level (its =s) the line can't close, as lodestar's luaString picks it
// (modules/lodestar, internal/plan/hyprland.go), since the line comes from
// outside: a picture's link from its feed, an app's desktop entry, what's
// typed in the launcher.
.pragma library

// One argument for sh.
function quote(arg) {
    return "'" + String(arg).replace(/'/g, "'\\''") + "'"
}

// hyprctl's arguments that run the command line.
function hyprctl(line) {
    let eq = ""
    while (line.includes("]" + eq + "]") || line.endsWith("]" + eq))
        eq += "="
    return ["hyprctl", "eval", `hl.exec_cmd([${eq}[${line}]${eq}])`]
}
