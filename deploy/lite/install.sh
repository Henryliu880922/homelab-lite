#!/bin/sh
# HomeLab 精簡版的安裝工具。
# 只會寫入這三個位置：/opt/homelab-lite、/etc/homelab-lite、/etc/init.d/homelab-lite
# 「開機自動啟動」只在執行 enable 時才會加上。
APP=/opt/homelab-lite
DATA=/etc/homelab-lite
INIT=/etc/init.d/homelab-lite
PORT=4180
NEED_DISK_KB=20000
NEED_MEM_KB=22000
LOW_MEM_KB=10000
HERE=$(cd "$(dirname "$0")" && pwd) || exit 1

say() { printf '%s\n' "$*"; }
die() { printf '停止：%s\n' "$*" >&2; exit 1; }
mem_kb() { awk '/^MemAvailable:/{print $2}' /proc/meminfo; }
mb() { echo "$(($1 / 1024)) MB"; }
running() { pidof homelab-lite >/dev/null 2>&1; }

check() {
	[ "$(id -u)" = 0 ] || die "需要 root 權限"
	[ -f /etc/rc.common ] || die "這台不是 OpenWrt"
	[ "$(uname -m)" = aarch64 ] || die "這個檔案只給 aarch64（ARM64）用，這台是 $(uname -m)"
	(cd "$HERE" && sha256sum -c SHA256SUMS >/dev/null 2>&1) || die "檔案不完整，請重新複製一次"
	where=/overlay
	[ -d "$where" ] || where=/
	disk=$(df -k "$where" | awk 'END{print $(NF-2)}')
	[ "$disk" -ge "$NEED_DISK_KB" ] || die "儲存空間只剩 $(mb "$disk")，需要 $(mb $NEED_DISK_KB)"
	mem=$(mem_kb)
	say "✓ 系統與檔案沒有問題"
	say "✓ 儲存空間可用 $(mb "$disk")"
	if [ "$mem" -ge "$NEED_MEM_KB" ] || running; then
		say "✓ 記憶體可用 $(mb "$mem")"
	else
		die "記憶體只剩 $(mb "$mem")，低於 $(mb $NEED_MEM_KB)，現在啟動有風險"
	fi
	if ! running && netstat -ltn 2>/dev/null | grep -q ":$PORT "; then
		die "$PORT 埠已經有別的程式在用"
	fi
	say
	say "偵測到的設定："
	"$HERE/homelab-lite" -detect || die "讀不到網路設定"
	say
	say "檢查完成，沒有修改任何東西。"
}

ask_password() {
	say "請設定控制台密碼（至少 8 個字元，輸入時不會顯示）："
	read -r -s one || exit 1
	say "再輸入一次："
	read -r -s two || exit 1
	[ "$one" = "$two" ] || die "兩次輸入不同，請執行 sh install.sh password 再試一次"
	[ "${#one}" -ge 8 ] || die "密碼太短，請執行 sh install.sh password 再試一次"
	printf '%s\n' "$one" | "$APP/homelab-lite" -data "$DATA" -set-password || die "密碼沒有存起來"
	say "✓ 密碼已設定"
}

# 只複製這一版的網頁，不帶舊版解壓縮後留下的檔案
copy_pages() {
	for f in $(awk '{print $2}' "$HERE/SHA256SUMS" | grep '^\./dist/'); do
		cp "$HERE/$f" "$APP/$f" || return 1
	done
}

update_files() {
	[ -x "$INIT" ] || die "還沒有安裝，請執行 sh install.sh install"
	check
	if running; then
		"$INIT" stop
		n=0
		while running && [ $n -lt 8 ]; do sleep 1; n=$((n + 1)); done
	fi
	install_files >/dev/null || exit 1
	say "✓ 檔案已更新，密碼和裝置名稱都保留"
	start_trial
}

install_files() {
	running && die "正在執行中，請先執行 sh install.sh stop"
	check
	mkdir -p "$APP" "$DATA" || die "無法建立資料夾"
	chmod 700 "$DATA"
	rm -rf "$APP/dist"
	mkdir -p "$APP/dist/assets"
	cp "$HERE/homelab-lite" "$APP/homelab-lite" && copy_pages && cp "$HERE/LICENSE" "$HERE/OUI-LICENSE" "$HERE/THIRD-PARTY-NOTICES" "$APP/" || die "複製失敗"
	chmod 755 "$APP/homelab-lite"
	if [ -f "$DATA/lite.json" ]; then
		say "✓ 保留原有的 $DATA/lite.json"
	else
		"$APP/homelab-lite" -detect >"$DATA/lite.json.new" && mv "$DATA/lite.json.new" "$DATA/lite.json" || die "產生設定失敗"
	fi
	cp "$HERE/homelab-lite.init" "$INIT" && chmod 755 "$INIT" || die "複製失敗"
	say "✓ 檔案已安裝，還沒有啟動，也不會開機自動啟動"
	[ -f "$DATA/auth.json" ] || ask_password
	say "下一步：sh install.sh start"
}

start_trial() {
	[ -x "$INIT" ] || die "還沒有安裝"
	[ -f "$DATA/auth.json" ] || die "還沒有密碼，請先執行 sh install.sh password"
	running && die "已經在執行了"
	before=$(mem_kb)
	[ "$before" -ge "$NEED_MEM_KB" ] || die "記憶體只剩 $(mb "$before")，現在啟動有風險"
	"$INIT" start
	say "啟動中，觀察 15 秒的記憶體…"
	i=0
	while [ $i -lt 15 ]; do
		sleep 1
		i=$((i + 1))
		now=$(mem_kb)
		if [ "$now" -lt "$LOW_MEM_KB" ]; then
			"$INIT" stop
			die "可用記憶體掉到 $(mb "$now")，已自動停止"
		fi
	done
	running || die "沒有成功啟動，請看：logread -e homelab-lite"
	say "✓ 執行中。可用記憶體：啟動前 $(mb "$before")，現在 $(mb "$now")"
	say "請用瀏覽器開啟：https://$(sed -n 's/.*"listen": *"\([^"]*\)".*/\1/p' "$DATA/lite.json")"
}

show_status() {
	if running; then
		say "執行中，使用記憶體 $(awk '/^VmRSS:/{print int($2/1024)" MB"}' "/proc/$(pidof homelab-lite | awk '{print $1}')/status")"
	else
		say "沒有執行"
	fi
	say "路由器可用記憶體：$(mb "$(mem_kb)")"
	if [ -x "$INIT" ] && "$INIT" enabled; then say "開機自動啟動：開"; else say "開機自動啟動：關"; fi
}

uninstall() {
	if [ -x "$INIT" ]; then
		"$INIT" stop
		"$INIT" disable
	fi
	rm -f "$INIT"
	rm -rf "$APP" "$DATA"
	say "✓ 已移除。路由器回到安裝前的狀態。"
}

case "$1" in
check) check ;;
install) install_files ;;
update) update_files ;;
password) [ -x "$APP/homelab-lite" ] || die "還沒有安裝"; ask_password; ! running || "$INIT" restart ;;
start) start_trial ;;
stop) [ -x "$INIT" ] || die "還沒有安裝"; "$INIT" stop; say "已停止" ;;
status) show_status ;;
enable) [ -x "$INIT" ] || die "還沒有安裝"; "$INIT" enable; say "✓ 之後開機會自動啟動" ;;
disable) [ -x "$INIT" ] || die "還沒有安裝"; "$INIT" disable; say "✓ 之後開機不會自動啟動" ;;
uninstall) uninstall ;;
*) say "用法：sh install.sh check | install | update | password | start | stop | status | enable | disable | uninstall"; exit 1 ;;
esac
