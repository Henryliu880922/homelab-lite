#!/usr/bin/env python3
"""Turns index.json of the npm package oui-data (IEEE list, BSD-2-Clause) into agent/cmd/lite/oui.bin.

Usage: make-oui.py index.json oui.bin
Layout, big endian: count (4 bytes), then count records sorted by prefix (3 bytes prefix, 2 bytes
name number), then the names, one per line in number order.
"""
import json, re, struct, sys

BRANDS = [("tp-link", "TP-Link"), ("zyxel", "Zyxel"), ("lg electronics", "LG"), ("lg innotek", "LG"), ("samsung", "Samsung"),
          ("apple", "Apple"), ("google", "Google"), ("amazon", "Amazon"), ("xiaomi", "Xiaomi"), ("beijing xiaomi", "Xiaomi"),
          ("espressif", "Espressif"), ("seiko epson", "Epson"), ("sony interactive", "PlayStation"), ("sony", "Sony"),
          ("nintendo", "Nintendo"), ("azurewave", "AzureWave"), ("asustek", "ASUS"), ("hon hai", "Foxconn"), ("intel", "Intel"),
          ("realtek", "Realtek"), ("microsoft", "Microsoft"), ("hewlett packard", "HP"), ("hp inc", "HP"), ("d-link", "D-Link"),
          ("huawei", "Huawei"), ("guangdong oppo", "OPPO"), ("vivo mobile", "vivo"), ("panasonic", "Panasonic"), ("tuya", "Tuya"),
          ("raspberry pi", "Raspberry Pi"), ("synology", "Synology"), ("qnap", "QNAP"), ("liteon", "Lite-On"), ("lite-on", "Lite-On")]
TAIL = re.compile(r"[\s,.]+(co|ltd|inc|corp|corporation|company|limited|llc|gmbh|ag|s\.?a|b\.?v|technology|technologies|electronics|international|systems|group|communications|pte|pty|oy|ab|kg)\.?$", re.I)


def short(raw):
    name = " ".join(raw.split("\n")[0].split())
    low = name.lower()
    for start, brand in BRANDS:
        if low.startswith(start) and not low[len(start):len(start) + 1].isalpha():
            return brand
    name = re.sub(r"\(.*?\)", "", name).strip()
    while (cut := TAIL.sub("", name)) and cut != name:
        name = cut
    return name[:28].strip(" ,.")


source = json.load(open(sys.argv[1], encoding="utf-8"))
rows = {k: short(v) for k, v in source.items() if re.fullmatch(r"[0-9A-Fa-f]{6}", k)}
rows = {k: v for k, v in rows.items() if v and v.lower() != "private"}
names = sorted(set(rows.values()))
number = {n: i for i, n in enumerate(names)}
assert len(names) < 65536
with open(sys.argv[2], "wb") as out:
    out.write(struct.pack(">I", len(rows)))
    for prefix in sorted(rows, key=lambda k: int(k, 16)):
        out.write(bytes.fromhex(prefix) + struct.pack(">H", number[rows[prefix]]))
    out.write("\n".join(names).encode())
