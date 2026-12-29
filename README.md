# HomeLab 精簡版

中文 | [English](README.en.md)

給記憶體很少的 OpenWrt 路由器用的監看控制台。只顯示路由器、外網、裝置、Wi-Fi 和交換器的狀態，不修改路由器設定。

改自 [imetn/homelab-os](https://github.com/imetn/homelab-os)。這是修改版，不是原作者發行的版本，有問題請不要回報給原作者。

- 安裝、更新、移除和設定：[deploy/lite/README.md](deploy/lite/README.md)
- 安全說明：[SECURITY.md](SECURITY.md)
- 原專案的說明：[docs/upstream](docs/upstream/README.md)

![概覽頁，圖中都是虛構資料](docs/images/lite-overview.png)

更多畫面：[拓撲](docs/images/lite-topology.png)、[交換器](docs/images/lite-switch.png)。各版的變更見 [RELEASE-NOTES.md](RELEASE-NOTES.md)。

## 適用的機型

只在 ASUS RT-AX3000S（aarch64，OpenWrt 25.12.7）上執行過。安裝檔只給 aarch64。安裝時需要約 20 MB 儲存空間和 22 MB 可用記憶體，執行時約使用 9 MB。

## 程式碼

精簡版在 `agent/cmd/lite`、`lite` 和 `deploy/lite`。其餘是原專案的程式碼，精簡版只用到其中一部分，`docs` 裡的其他文件也都屬於原專案。

## AI 協助

精簡版的程式碼、測試和文件是用 Claude Code 撰寫的，由維護者提出需求，並在自己的路由器上安裝和試用。使用前請自行評估。

## 授權

[MIT 授權](LICENSE)，和原專案相同。版權所有 (c) 2026 HomeLab OS contributors。轉發時要保留版權聲明和授權全文。網路卡品牌清單另有授權，見 [OUI-LICENSE](deploy/lite/OUI-LICENSE)。安裝檔內其他第三方套件的授權見 [THIRD-PARTY-NOTICES](deploy/lite/THIRD-PARTY-NOTICES)。
