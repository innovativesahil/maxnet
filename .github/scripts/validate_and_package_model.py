#!/usr/bin/env python3
"""Validates and packages firmware binaries for a specific router model.
Verifies image integrity, computes SHA-256, and writes canonical model artifacts.
"""
import os
import sys
import hashlib
import shutil
import re

ALIAS_FALLBACK = {
    "jidu6601": "jidu6j01",
    "jidu6701": "jidu6j01",
    "jidu6201": "jidu6j01",
}

def calc_sha256(filepath):
    h = hashlib.sha256()
    with open(filepath, "rb") as f:
        while chunk := f.read(65536):
            h.update(chunk)
    return h.hexdigest()

def find_artifact(raw_bin_dir, kind, exts, num_suffixes):
    candidates = []
    for root, _, files in os.walk(raw_bin_dir):
        for fname in sorted(files):
            lower = fname.lower()
            if kind in lower and any(lower.endswith(ext) for ext in exts):
                candidates.append((os.path.join(root, fname), fname, lower))

    for suffix in num_suffixes:
        # Prefer standalone jio_jidu* profiles when multiple variants exist
        preferred = [c for c in candidates if suffix in c[2] and "jio_jidu" in c[2]]
        if preferred:
            return preferred[0][0]
        matched = [c for c in candidates if suffix in c[2]]
        if matched:
            return matched[0][0]
    return None

def main():
    if len(sys.argv) < 6:
        print("Usage: validate_and_package_model.py <model_id> <raw_bin_dir> <out_dir> <tag_name> <channel> [build_num]")
        sys.exit(1)

    model_id = sys.argv[1].lower().strip()
    raw_bin_dir = sys.argv[2]
    out_dir = sys.argv[3]
    tag_name = sys.argv[4]
    channel = sys.argv[5].lower().strip()
    build_num = int(sys.argv[6]) if len(sys.argv) > 6 else 1

    os.makedirs(out_dir, exist_ok=True)

    asset_model = ALIAS_FALLBACK.get(model_id, model_id)
    canonical_name = f"maxnet-{model_id}-sysupgrade.bin"
    suffixes = []
    for m in (model_id, asset_model):
        s = re.sub(r'^jidu', '', m)
        if s and s not in suffixes:
            suffixes.append(s)

    found_bin = find_artifact(raw_bin_dir, "sysupgrade", (".bin", ".ubi"), suffixes)
    if not found_bin:
        print(f"Error: No sysupgrade binary found for model {model_id} (suffixes={suffixes}) in {raw_bin_dir}")
        sys.exit(1)

    out_file = os.path.join(out_dir, canonical_name)
    shutil.copy2(found_bin, out_file)
    file_size = os.path.getsize(out_file)

    if file_size < 10485760:  # < 10MB
        print(f"Error: Generated image {out_file} is suspiciously small ({file_size} bytes)")
        sys.exit(1)

    sha256 = calc_sha256(out_file)
    print(f"Successfully packaged {canonical_name}: {file_size} bytes, SHA256={sha256} (channel={channel}, tag={tag_name}, build={build_num})")

    # Search for and package optional initramfs (.itb)
    found_itb = find_artifact(raw_bin_dir, "initramfs", (".bin", ".itb"), suffixes)
    if found_itb:
        itb_out = os.path.join(out_dir, f"maxnet-{model_id}-initramfs.itb")
        shutil.copy2(found_itb, itb_out)
        print(f"Packaged initramfs: {itb_out} (SHA256={calc_sha256(itb_out)})")

    # Search for and package optional factory image (.ubi / .bin)
    found_factory = find_artifact(raw_bin_dir, "factory", (".ubi", ".bin"), suffixes)
    if found_factory:
        ext = ".ubi" if found_factory.endswith(".ubi") else ".bin"
        factory_out = os.path.join(out_dir, f"maxnet-{model_id}-factory{ext}")
        shutil.copy2(found_factory, factory_out)
        print(f"Packaged factory image: {factory_out} (SHA256={calc_sha256(factory_out)})")

if __name__ == "__main__":
    main()
