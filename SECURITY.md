# 安全說明

這份說明只適用於精簡版。A short English summary is in [README.en.md](README.en.md#settings). 原專案的在 [docs/upstream/SECURITY.md](docs/upstream/SECURITY.md)。

**回報問題**：請用這個儲存庫 Security 頁的私密回報，不要開公開 issue。不要附上 `/etc/homelab-lite` 裡的任何檔案。

**設計**

- 只監聽路由器的 LAN 位址，埠號 4180，HTTPS。憑證由路由器自己產生，所以瀏覽器會警告一次。
- 只有 `consoleSubnets` 裡的網段能連線，其他來源在 TLS 交握之前就會被關閉。不要從外網轉發這個埠號。
- 需要密碼登入。`auth.json` 不存在或損壞時會鎖住，不會開放。
- 沒有任何修改路由器設定的功能。網頁能寫入的只有它自己的資料：裝置名稱，以及拓撲圖上的交換器。

**已知限制**

- 程式以 root 執行，因為要讀取連線表和 Wi-Fi 資訊。
- 能讀取 `/etc/homelab-lite` 的人等同於控制台管理員。
- 交換器的 SNMPv2 讀取字串以原文存在 `/etc/homelab-lite/layout.json`（只有 root 能讀），在網路上傳送時也不加密。

**會送出的連線**

- 每分鐘從每條外網線路 ping 一次 `1.1.1.1`，沒有人開網頁時也會。可以在 `lite.json` 的 `pingHost` 更改。
- 有人開著網頁時：向你設定的交換器送出 SNMP 讀取要求，並向在線但沒有名稱的裝置各問一次名稱（mDNS）。
- 按下測速時，由瀏覽器連到 speed.cloudflare.com，路由器不參與。
