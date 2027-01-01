# Pages for the user

Read-only pages, served by the hub, their source kept here. One folder each,
`index.html` inside.

| folder | page | what |
|---|---|---|
| `nalthis/` | https://hub.romainncls.dev/art/hamxpnnpe4kalikhxhfa/ | the Plasma theme: the picks, the palette's knobs to try, what was turned down (`../decisions.md`, "Nalthis theme") |
| `lumar/` | https://hub.romainncls.dev/art/5363ugqrpws2bcvdboua/ | the Hyprland session's look: as picked on 4 Nov 2026 and now (`../hyprland.md`, Phases, 4) |

Both were claude.ai artifacts until 1 Jan 2027 (hub #128), where Claude can't
publish any more. Their original files were on neither this repo nor menadion,
so these are rebuilt from the repo, not copies. Only the old pages, private
and frozen, have the rest:

- https://claude.ai/artifact/RWy7GszZyTmP19Q9hXr9sF: Nalthis, with the
  research as first shown;
- https://claude.ai/artifact/4qoiTRCu5ectVG2SmLvgnF: lumar, with the saved
  preset itself in its store. What was built from it an hour later is commit
  2afd026, the page's "4 November" column.

The pages hold copies of the themes' values (colors, opacities, corners):
change them there too when a theme changes. Nalthis's has
`modules/nalthis/pkg/palette.go` ported to JavaScript; `nalthis tokens` says
if they agree. `nalthis/screenshot.jpg` is a copy of the theme's own
preview (`hub publish` skips symlinks).

After a change, publish at the same link:

```sh
/usr/lib/hub-runner/hub publish -artifact hamxpnnpe4kalikhxhfa docs/pages/nalthis
/usr/lib/hub-runner/hub publish -artifact 5363ugqrpws2bcvdboua docs/pages/lumar
```
