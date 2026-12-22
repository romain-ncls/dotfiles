#!/usr/bin/env bash
# Runs inside the container (as root), from test/prompts.sh.
set -euo pipefail

failed=0
say()  { printf '\n\033[1;36m### %s\033[0m\n' "$*"; }
fail() { printf '\033[1;31mFAIL: %s\033[0m\n' "$*"; failed=1; }
ok()   { printf '\033[32mok: %s\033[0m\n' "$*"; }

say "setup"
pacman-key --init >/dev/null 2>&1
pacman-key --populate archlinux >/dev/null 2>&1
pacman -Sy --noconfirm expect tree >/dev/null 2>&1
useradd -m -s /bin/bash romain
echo romain:secret | chpasswd
echo 'romain ALL=(ALL:ALL) ALL' >/etc/sudoers.d/10-romain

mkdir -p /repo/hosts/box
cat >/repo/hosts/box/host.yaml <<Y
modules: [base, one, two]
user: {name: romain}
Y
mkdir -p /repo/modules/base/system/etc
printf 'packages: [base, base-devel, expect]\n' >/repo/modules/base/module.yaml
for m in one two; do
	mkdir -p "/repo/modules/$m/pkg"
	cat >"/repo/modules/$m/pkg/PKGBUILD" <<P
pkgname=prompt-test-$m
pkgver=1
pkgrel=1
arch=(any)
package() { install -Dm644 PKGBUILD "\$pkgdir/usr/share/prompt-test/$m" 2>/dev/null || install -Dm644 "\$startdir/PKGBUILD" "\$pkgdir/usr/share/prompt-test/$m"; }
P
	touch "/repo/modules/$m/module.yaml"
done
chown -R romain: /repo

# run NAME COMMAND…: lodestar's commands as romain, one after the other on
# the same terminal, their transcript in /tmp/NAME
run() {
	local name=$1 script=: c
	shift
	for c in "$@"; do script+="; lodestar $c --repo /repo --host box"; done
	runuser -u romain -- env -C /home/romain LANG=C.UTF-8 TERM=xterm \
		expect /prompts/answer.exp "/tmp/$name" sh -c "$script"
}
# passwords NAME WANT WHAT: how many times the run asked for the password
passwords() {
	local n
	n=$(grep -c 'password for' "/tmp/$1" || true)
	if ((n == $2)); then ok "$3: password asked $n time(s)"; else fail "$3: password asked $n time(s), not $2"; fi
}

say "an apply with two local builds and a system file"
printf 'test\n' >/repo/modules/base/system/etc/issue
run both apply
cat /tmp/both
passwords both 1 "builds and root steps"
pacman -Q prompt-test-one prompt-test-two >/dev/null || fail "not installed"

say "its log"
log=/home/romain/.local/state/lodestar/logs/last.log
cat $log
for line in '(sudo: asked for the password)' '==> Finished making: prompt-test-two' 'Package (1) ' 'Done.'; do
	grep -qF "$line" $log || fail "the log lacks: $line"
done
grep -qP '\x1b|==>B' $log && fail "escape sequences in the log"

say "an apply with only a local build, then a prune on the same terminal"
echo '# changed' >>/repo/modules/one/pkg/PKGBUILD
run build apply prune
passwords build 1 "a build, then pacman -Rns"
grep -q 'Do you want to remove' /tmp/build || fail "prune asked nothing"

say "pacman's question comes after its list"
bad=0
for i in $(seq 20); do # it was wrong once in four
	run order prune
	list=$(grep -abo 'Total Removed Size' /tmp/order | head -1 | cut -d: -f1)
	question=$(grep -abo 'Do you want to remove' /tmp/order | head -1 | cut -d: -f1)
	if [[ -z $list || -z $question ]]; then cat /tmp/order; fail "no question"; break; fi
	((list < question)) || { bad=$((bad + 1)); cp /tmp/order /tmp/misordered; }
done
if ((bad)); then
	cat /tmp/misordered
	fail "the question came first $bad times out of $i"
else
	ok "in order $i times out of $i"
fi

((failed)) && exit 1
say "all good"
