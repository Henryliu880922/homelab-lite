# HomeLab 精簡版（ASUS RT-AX3000S / OpenWrt aarch64）

改自 [imetn/homelab-os](https://github.com/imetn/homelab-os)，授權見 `LICENSE`（MITNC-1.0）。轉發時要保留整份授權和第 2 節的排除條款。
這是修改版，不是原作者發行的版本，有問題請不要回報給原作者。

## 安裝

每次只貼一行，等它跑完再貼下一行。

1. 在 Mac 的終端機，把檔案複製到路由器：

       scp -O ~/Downloads/homelab-lite-arm64.tar.gz 你的帳號@路由器IP:/root/

2. 在路由器的終端機解壓縮：

       cd /root && tar xzf homelab-lite-arm64.tar.gz && cd homelab-lite

3. 檢查。這一步只讀取，不修改任何東西：

       sh install.sh check

4. 安裝檔案並設定密碼。這一步不會啟動：

       sh install.sh install

5. 試用。重新開機後不會自動啟動：

       sh install.sh start

6. 用瀏覽器開啟 `https://路由器IP:4180`。憑證是路由器自己產生的，瀏覽器會警告一次。

用幾天確定沒問題，再開啟開機自動啟動：`sh install.sh enable`

## 更新

把新的壓縮檔複製到 `/root/` 並解壓縮，再執行 `sh install.sh update`。密碼、設定和裝置名稱會保留。

## 停止與移除

    sh install.sh status      # 看記憶體用量
    sh install.sh stop        # 停止
    sh install.sh uninstall   # 停止並刪除它自己的所有檔案

安裝只會新增 `/opt/homelab-lite`、`/etc/homelab-lite`、`/etc/init.d/homelab-lite`。
它不修改網路、防火牆、DNS、AdGuard Home、VPN 或 nginx。
更新韌體後程式不會保留，需要重新安裝。

## 保留與拿掉的功能

頁面：

- 概覽：外網線路的狀態、延遲和網速，24 小時流量，Wi-Fi 訊號分布，服務狀態。
- 拓撲：外網、路由器、網段（或網路孔與 Wi-Fi）和裝置的關係與流量。可以在網路孔後面加入交換器，填上名稱、孔數，以及哪個網段或裝置接在哪一孔。交換器支援 SNMP 時可以自動讀取，見下面。
- 裝置：列表、圖示、接在哪裡、訊號、即時網速和改名。名稱依序取自：你取的名字、路由器的固定位址設定、DHCP、裝置自己回報的名稱（mDNS，只問在線而且沒有名稱的裝置），都沒有就顯示網路卡品牌和 IP 的最後一段。
- 硬體：系統用量、網路孔、Wi-Fi 頻道。
- 測速：按下按鈕才會測。測速在瀏覽器裡進行，瀏覽器會直接連到 speed.cloudflare.com，路由器只負責轉送。

拿掉：所有會修改路由器的功能（防火牆、裝置限速與封鎖、DNS、分流、代理）、長期歷史資料庫、Docker、儲存、抓包、通知、戶型圖和 AI 功能。24 小時流量只存在記憶體，重新啟動後重新計算。

## 設定

`/etc/homelab-lite/lite.json`。`consoleSubnets` 是可以開啟控制台的網段，預設只有 `lan` 和管理網段。修改後執行 `/etc/init.d/homelab-lite restart`。

為了顯示線路狀態和延遲，路由器每分鐘會從每條外網線路 ping 一次 Cloudflare 的公用 DNS，沒有人開網頁時也會。要換成別的主機，改 `lite.json` 裡的 `pingHost`，只能填 IPv4 位址。

### 自動讀取交換器

先在交換器的管理頁啟用 SNMPv2，再到拓撲頁編輯交換器，填上它的位址和讀取字串（Get Community）。

- 只會送出讀取要求，而且只在有人開著控制台時才讀，每 5 秒一次。
- 讀取字串存在 `/etc/homelab-lite/layout.json`，只有 root 能讀，網頁拿不到。SNMPv2 在網路上不加密，所以不要拿管理密碼當讀取字串。
- 查看交換器回了什麼：`/opt/homelab-lite/homelab-lite -check`

## 從原始碼編譯

網路卡品牌來自 npm 套件 oui-data（IEEE 清單，授權見 `OUI-LICENSE`），用 `deploy/lite/make-oui.py` 轉成 `agent/cmd/lite/oui.bin`。

需要 Go、Node.js 和 pnpm。執行 `pnpm install`，再執行 `sh deploy/lite/build.sh`。

- 程式在 `agent/cmd/lite`，網頁在 `lite`，安裝檔在 `deploy/lite`。
- 原專案的 README 和 SECURITY 移到 `docs/upstream`。程式碼裡改過的檔案只有 `.gitignore`、`agent/arch_guards_test.go` 和 `tests/i18n.test.mjs`。後兩個是測試規則，替精簡版加了例外：測試用的私人 IP、裝置改名不寫稽核紀錄、介面有自己的中英文文字。
