# HomeLab Lite

[中文](README.md) | English

A monitoring console for OpenWrt routers with very little memory. It shows the state of the router, its WAN lines, devices, Wi-Fi and a switch behind it. It does not change any router setting.

Based on [imetn/homelab-os](https://github.com/imetn/homelab-os). This is a modified version, not a release by the original author. Please do not report its problems there.

![Overview page, all data is made up](docs/images/lite-overview.png)

More pictures: [topology](docs/images/lite-topology.png), [with a switch](docs/images/lite-switch.png). Changes are listed in [RELEASE-NOTES.md](RELEASE-NOTES.md) (Chinese and English).

The web page is in Traditional Chinese and English. It follows the browser language and can be switched at the top. The installer messages are in Traditional Chinese only.

## Tested on

One device: ASUS RT-AX3000S (aarch64, 256 MB RAM) with OpenWrt 25.12.7. The package is built for aarch64 only. The installer asks for about 20 MB of free storage and 22 MB of available memory. The program used about 9 MB there.

## What it shows

- Overview: state, latency and speed of each WAN line, traffic of the last 24 hours, Wi-Fi signal levels, services.
- Topology: WAN lines, router, networks or ports, and devices with their live speed. A switch behind a port can be added by hand. If it supports SNMPv2, the link, speed and traffic of its ports are read from it.
- Devices: name, address, where it is connected, signal and live speed. Devices can be renamed.
- Hardware: processor, memory, storage, temperature, ports and Wi-Fi channels.
- Speed test: runs in the browser against speed.cloudflare.com when you press the button.

Everything in the original that changes the router was removed, and so were its database, Docker, storage and AI features. History is kept in memory only.

## Install

Run one line at a time.

1. On your computer, copy the package to the router:

       scp -O homelab-lite-arm64.tar.gz root@ROUTER_IP:/root/

2. On the router, unpack it:

       cd /root && tar xzf homelab-lite-arm64.tar.gz && cd homelab-lite

3. Check the router. This only reads:

       sh install.sh check

4. Install the files and set a password. This does not start the program:

       sh install.sh install

5. Start it. It will not start again after a reboot:

       sh install.sh start

6. Open `https://ROUTER_IP:4180`. The router made the certificate itself, so the browser warns once.

When you are happy with it, `sh install.sh enable` starts it at boot. `sh install.sh update` installs a newer package and keeps your settings. `sh install.sh uninstall` stops it and deletes all of its files.

It writes only to `/opt/homelab-lite`, `/etc/homelab-lite` and `/etc/init.d/homelab-lite`. A firmware upgrade removes it.

## Settings

`/etc/homelab-lite/lite.json`, then `/etc/init.d/homelab-lite restart`.

- `consoleSubnets`: the networks that may open the console. The default is `lan` plus a management network, if there is one.
- `pingHost`: the IPv4 address that is pinged once a minute on every WAN line, also when nobody has the page open. The default is `1.1.1.1`.

See [SECURITY.md](SECURITY.md) (Chinese) for the design and the known limits. In short: LAN only, HTTPS and a password, runs as root, never forward its port to the internet.

## Build

You need Go, Node.js and pnpm. Run `pnpm install`, then `sh deploy/lite/build.sh`.

The lite version is in `agent/cmd/lite`, `lite` and `deploy/lite`. The rest belongs to the original project, which is described in [docs/upstream](docs/upstream/README.en.md).

## Made with AI assistance

The code, tests and documents of the lite version were written with Claude Code. The maintainer set the requirements, and installed and tried it on their own router. Judge for yourself whether that is good enough for yours.

## License

[MIT License](LICENSE), the same as the original. Copyright (c) 2026 HomeLab OS contributors. Keep the copyright notice and the license text when you pass it on. The list of network card makers has its own license, see [OUI-LICENSE](deploy/lite/OUI-LICENSE). The other third-party parts in the package are listed in [THIRD-PARTY-NOTICES](deploy/lite/THIRD-PARTY-NOTICES).
