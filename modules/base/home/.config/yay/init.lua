-- yay (13 and later) runs this on top of config.json. During yay -Syu, so
-- during lodestar upgrade too, the hooks below leave out the AUR updates that
-- look wrong and say why. Any error in here stops yay before it installs
-- anything from the AUR. Why: docs/decisions.md, Tooling.

-- The repo packages first, then the AUR's. In one go, yay would also hold the
-- repo packages that a held update needs: a partial upgrade.
yay.opt.combined_upgrade = false

-- Who maintains each AUR package the repo declares: a package added to a
-- module gets its line here. Before writing a new name over an old one, read
-- what its owner changed: https://aur.archlinux.org/cgit/aur.git/log/?h=<package>
local maintainers = {
  ["bemoji"] = "thayne",
  ["brave-bin"] = "brave",
  ["bws-bin"] = "veggieTanuki",
  ["claude-code"] = "cg505",
  ["crosspipe"] = "aperez",
  ["droidcam"] = "mhdi",
  ["gitkraken"] = "Azd325",
  ["jetbrains-toolbox"] = "freswa",
  ["limine-mkinitcpio-hook"] = "Zesko",
  ["limine-snapper-sync"] = "Zesko",
  ["packet"] = "yochananmarqos",
  ["s5cmd-bin"] = "zxp19821005",
  ["spotify"] = "gromit",
  ["tela-icon-theme"] = "yochananmarqos",
  ["ttf-literata"] = "toropisco",
  ["ttf-ms-fonts"] = "alerque",
  ["v4l2loopback-dc-dkms"] = "mhdi",
  ["visual-studio-code-bin"] = "dcelasun",
  ["wl-screenrec"] = "rosalyng",
  ["yay"] = "jguer",
}

-- An update waits this long, so that others can notice a bad one first.
local wait_days = 3

-- These don't wait; their maintainer is still checked.
local no_wait = {
  ["brave-bin"] = true, -- security fixes
  ["claude-code"] = true, -- updated so often that it could wait forever
  ["yay"] = true, -- a new pacman can break it until it is rebuilt
}

local function from_aur(p)
  return p.repository == "aur" or p.repository == "devel"
end

-- What is wrong with an AUR package, or nil.
local function doubt(p)
  local known = maintainers[p.name]
  local now = p.maintainer ~= "" and p.maintainer or "nobody" -- orphaned
  if not known then
    return "no maintainer recorded for it (the AUR says " .. now .. ")"
  end
  if p.maintainer ~= known then
    return "its maintainer was " .. known .. ", now it is " .. now
  end
  if not no_wait[p.name] and os.time() - p.last_modified < wait_days * 24 * 60 * 60 then
    return "changed less than " .. wait_days .. " days ago"
  end
  return nil
end

-- The AUR packages an update newly depends on, and what is wrong with them.
local doubtful_deps = {}

yay.create_autocmd("UpgradeSelect", {
  desc = "hold the AUR updates from a new maintainer, or too recent",
  callback = function(event)
    for _, p in ipairs(event.data.pulled_dependencies) do
      if from_aur(p) then
        doubtful_deps[p.name] = doubt(p)
      end
    end

    local held = {}
    for _, p in ipairs(event.data.upgrades) do
      if from_aur(p) then
        local why = doubt(p)
        if why then
          yay.log.warn("held: " .. p.name .. " " .. p.remote_version .. ": " .. why)
          table.insert(held, p.name)
        end
      end
    end

    if #held > 0 then
      yay.log.info("For a maintainer: read what they changed, then record them in"
        .. " ~/dotfiles/modules/base/home/.config/yay/init.lua and run lds apply."
        .. " yay -S <package> updates one without this check.")
    end
    return { exclude = held, skip_menu = false }
  end,
})

-- A new dependency can't be left out by itself, and yay doesn't say which
-- update needs it. It goes when that update is held; if it is still here, stop.
yay.create_autocmd("AURPreInstall", {
  desc = "stop at a new AUR dependency that looks wrong",
  callback = function(event)
    for _, p in ipairs(event.data.packages) do
      local why = doubtful_deps[p.name]
      if why then
        yay.abort("an AUR update now needs another AUR package, " .. p.name .. ": " .. why
          .. ". No AUR package was updated. To go on without them, run this again and"
          .. " answer aur to 'Packages to exclude'.")
      end
    end
  end,
})
