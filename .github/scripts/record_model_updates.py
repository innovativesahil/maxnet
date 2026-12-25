#!/usr/bin/env python3
"""Records new GitHub CI build entries into each updates/jidu<model>.json manifest.

Safe dual-channel release model for 11k+ production routers:
  - Every CI build defaults to:
      beta: True, tested: False, push_update: False, yanked: False, rollout_pct: 100
  - Opted-in Beta Testers automatically see and test new builds immediately without editing JSON.
  - Public Stable users (11k+) NEVER receive an unverified build until `push_update` (or `tested`) is set True
    for the verified router model(s).
"""
import os
import sys
import json
import hashlib
import glob

MODELS = [
    "jidu6911", "jidu6811", "jidu6611", "jidu6411", "jidu6111",
    "jidu6801", "jidu6401", "jidu6601", "jidu6701", "jidu6101", "jidu6j01"
]
MAX_VERSIONS = 8


def calc_sha256(filepath):
    if not os.path.isfile(filepath):
        return ""
    h = hashlib.sha256()
    with open(filepath, "rb") as f:
        while chunk := f.read(65536):
            h.update(chunk)
    return h.hexdigest()


def main():
    if len(sys.argv) < 6:
        print("Usage: record_model_updates.py <release_files_dir> <tag_name> <build_num> <version> <updates_dir> [repo]")
        sys.exit(1)

    release_dir = sys.argv[1]
    tag_name = sys.argv[2]
    build_num = int(sys.argv[3])
    raw_version = sys.argv[4]
    updates_dir = sys.argv[5]
    repo = sys.argv[6] if len(sys.argv) > 6 else os.environ.get("GITHUB_REPOSITORY", "ohhmax/maxnet")

    clean_version = raw_version.lstrip("vV")
    os.makedirs(updates_dir, exist_ok=True)

    print(f"[*] Recording build #{build_num} (version {clean_version}) into {updates_dir}...")

    alias_fallback = {
        "jidu6601": "jidu6j01",
        "jidu6701": "jidu6j01",
        "jidu6201": "jidu6j01",
    }

    for model in MODELS:
        asset_model = model
        json_path = os.path.join(updates_dir, f"{model}.json")
        bin_name = f"maxnet-{asset_model}-sysupgrade.bin"
        bin_path = os.path.join(release_dir, bin_name)

        if not os.path.isfile(bin_path):
            matches = glob.glob(f"{release_dir}/**/{bin_name}", recursive=True)
            if matches:
                bin_path = matches[0]

        if not os.path.isfile(bin_path) and model in alias_fallback:
            asset_model = alias_fallback[model]
            bin_name = f"maxnet-{asset_model}-sysupgrade.bin"
            bin_path = os.path.join(release_dir, bin_name)
            if not os.path.isfile(bin_path):
                matches = glob.glob(f"{release_dir}/**/{bin_name}", recursive=True)
                if matches:
                    bin_path = matches[0]

        if not os.path.isfile(bin_path):
            print(f"  [-] Skipping {model}: no sysupgrade binary found in {release_dir}")
            continue

        file_sha = calc_sha256(bin_path)
        file_size = os.path.getsize(bin_path)
        download_url = f"https://github.com/{repo}/releases/download/{tag_name}/{bin_name}"

        itb_name = f"maxnet-{asset_model}-initramfs.itb"
        itb_path = os.path.join(release_dir, itb_name)
        if not os.path.isfile(itb_path):
            matches = glob.glob(f"{release_dir}/**/{itb_name}", recursive=True)
            if matches:
                itb_path = matches[0]
        itb_url = f"https://github.com/{repo}/releases/download/{tag_name}/{itb_name}" if os.path.isfile(itb_path) else None
        itb_sha = calc_sha256(itb_path) if os.path.isfile(itb_path) else None

        factory_name = f"maxnet-{asset_model}-factory.ubi" if os.path.isfile(os.path.join(release_dir, f"maxnet-{asset_model}-factory.ubi")) else f"maxnet-{asset_model}-factory.bin"
        factory_path = os.path.join(release_dir, factory_name)
        if not os.path.isfile(factory_path):
            matches = glob.glob(f"{release_dir}/**/{factory_name}", recursive=True)
            if matches:
                factory_path = matches[0]
        factory_url = f"https://github.com/{repo}/releases/download/{tag_name}/{factory_name}" if os.path.isfile(factory_path) else None
        factory_sha = calc_sha256(factory_path) if os.path.isfile(factory_path) else None

        new_entry = {
            "build": build_num,
            "version": clean_version,
            "channel": "beta",
            "beta": True,
            "tested": False,
            "push_update": False,
            "yanked": False,
            "rollout_pct": 100,
            "title": f"OpenWrt | V{clean_version}",
            "description": "Early build available to Beta Testers before public rollout.",
            "url": download_url,
            "sha256": file_sha,
            "size": file_size
        }
        if itb_url:
            new_entry["itb_url"] = itb_url
            new_entry["itb_sha256"] = itb_sha
        if factory_url:
            new_entry["factory_url"] = factory_url
            new_entry["factory_sha256"] = factory_sha

        existing_data = {"versions": []}
        if os.path.isfile(json_path):
            try:
                with open(json_path, "r", encoding="utf-8") as f:
                    loaded = json.load(f)
                    if isinstance(loaded, dict) and "versions" in loaded:
                        existing_data = loaded
            except Exception as e:
                print(f"[!] Warning reading {json_path}: {e}")

        versions = existing_data.get("versions", [])
        updated = False
        for item in versions:
            if item.get("build") == build_num:
                item["version"] = clean_version
                item["url"] = download_url
                if file_sha:
                    item["sha256"] = file_sha
                if file_size:
                    item["size"] = file_size
                if itb_url:
                    item["itb_url"] = itb_url
                    item["itb_sha256"] = itb_sha
                if factory_url:
                    item["factory_url"] = factory_url
                    item["factory_sha256"] = factory_sha
                updated = True
                break

        if not updated:
            versions.insert(0, new_entry)

        # Always keep the newest entries AND preserve the newest pushed stable release so rollback-free stable stays intact
        versions.sort(key=lambda x: int(x.get("build", 0)), reverse=True)
        stable_pinned = [v for v in versions if (v.get("push_update") or v.get("tested")) and not v.get("yanked")]
        kept = versions[:MAX_VERSIONS]
        if stable_pinned:
            top_stable = stable_pinned[0]
            if all(v.get("build") != top_stable.get("build") for v in kept):
                kept = kept[:-1] + [top_stable]
        existing_data["versions"] = kept

        with open(json_path, "w", encoding="utf-8") as f:
            json.dump(existing_data, f, indent=2)

        print(f"  [+] Updated {model}.json: build {build_num}, size={file_size}, sha256={file_sha[:12] if file_sha else 'pending'}...")

    print("[*] All model manifests updated successfully.")


if __name__ == "__main__":
    main()
