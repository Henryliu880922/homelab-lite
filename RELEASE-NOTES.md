# 發行說明 / Release notes

## 1.0.0-lite.8

- 新增英文介面。預設跟隨瀏覽器的語言，可以在右上角或登入頁切換，選擇會記在這個瀏覽器。安裝工具的訊息仍是繁體中文。
  English interface. It follows the browser language and can be switched at the top right or on the login page. The choice is kept in that browser. Installer messages stay in Traditional Chinese.
- 授權改為標準 MIT，和原專案目前的授權相同。
  The license is now standard MIT, the same as the original project uses today.
- 安裝檔附上第三方套件的授權聲明。
  The package includes the notices of the third-party software in it.

## 1.0.0-lite.7

第一個公開版本。只在一台 ASUS RT-AX3000S（OpenWrt 25.12.7）上試用。
First public version. Tried on a single ASUS RT-AX3000S with OpenWrt 25.12.7.

**功能 / Features**

- 概覽、拓撲、裝置、硬體和測速頁面，不修改路由器設定。
  Overview, topology, devices, hardware and speed test pages. Changes no router setting.
- 交換器可以手動加入拓撲圖，支援 SNMPv2 的可以讀取各孔的連線、速度和流量。
  Switches can be added to the topology. With SNMPv2, link, speed and traffic of each port are read.
- 沒有名稱的裝置會用 mDNS 詢問，問不到就顯示網路卡品牌。
  Devices without a name are asked over mDNS, or shown with the maker of their network card.
- 安裝工具：檢查、安裝、更新、開機自動啟動和完整移除。
  Installer with check, install, update, start at boot and complete removal.

**已知限制 / Known limits**

- 只有 aarch64 的安裝檔，介面只有繁體中文。
  Package for aarch64 only, interface in Traditional Chinese only.
- 防火牆開啟硬體流量分載時，網速可能偏低。
  Speeds can read too low when hardware flow offloading is on.
- 網速只計算裝置和網際網路之間的流量。看不出裝置連在哪一台 Mesh 主機。
  Device speeds count internet traffic only. It cannot tell which mesh unit a device is on.
- 24 小時流量只存在記憶體，重新啟動後重新計算。
  The 24 hour history is lost on restart.
