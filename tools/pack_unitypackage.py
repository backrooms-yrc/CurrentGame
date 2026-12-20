#!/usr/bin/env python3
"""Generate a standard Unity .unitypackage without requiring Unity Editor."""
import argparse
import hashlib
import io
import os
import sys
import tarfile
import time


def deterministic_guid(rel_path: str) -> str:
    return hashlib.md5(("currentgame:" + rel_path).encode("utf-8")).hexdigest()


def make_meta(guid: str, is_plugin_dll: bool = False) -> bytes:
    if is_plugin_dll:
        text = f"""fileFormatVersion: 2
guid: {guid}
PluginImporter:
  externalObjects: {{}}
  serializedVersion: 2
  iconMap: {{}}
  executionOrder: {{}}
  defineConstraints: []
  isPreloaded: 0
  isOverridable: 0
  isExplicitlyReferenced: 0
  validateReferences: 1
  platformData:
  - first:
      Any: 
    second:
      enabled: 1
      settings: {{}}
  userData: 
  assetBundleName: 
  assetBundleVariant: 
"""
    else:
        text = f"""fileFormatVersion: 2
guid: {guid}
MonoImporter:
  externalObjects: {{}}
  serializedVersion: 2
  defaultReferences: []
  executionOrder: 0
  icon: {{instanceID: 0}}
  userData: 
  assetBundleName: 
  assetBundleVariant: 
"""
    return text.encode("utf-8")


def add_bytes(tf: tarfile.TarFile, name: str, data: bytes) -> None:
    info = tarfile.TarInfo(name=name)
    info.size = len(data)
    info.mtime = int(time.time())
    info.mode = 0o644
    tf.addfile(info, io.BytesIO(data))


def build_package(dll_path: str, runtime_dir: str, out_path: str) -> None:
    os.makedirs(os.path.dirname(os.path.abspath(out_path)), exist_ok=True)
    entries = []
    if dll_path and os.path.isfile(dll_path):
        entries.append((dll_path, "Assets/Plugins/CurrentGame/CurrentGame.Sdk.dll", True))
    for root, _, files in os.walk(runtime_dir):
        for fname in sorted(files):
            full = os.path.join(root, fname)
            rel = os.path.relpath(full, runtime_dir).replace("\\", "/")
            unity_path = f"Assets/CurrentGame/Runtime/{rel}"
            entries.append((full, unity_path, False))

    with tarfile.open(out_path, "w:gz") as tf:
        for disk_path, unity_path, is_dll in entries:
            guid = deterministic_guid(unity_path)
            with open(disk_path, "rb") as f:
                data = f.read()
            add_bytes(tf, f"{guid}/asset", data)
            add_bytes(tf, f"{guid}/asset.meta", make_meta(guid, is_dll))
            add_bytes(tf, f"{guid}/pathname", unity_path.encode("utf-8"))
    print(f"Packed {len(entries)} asset(s) into {out_path}")


def verify_package(pkg_path: str) -> None:
    if not os.path.isfile(pkg_path):
        sys.exit(f"Package not found: {pkg_path}")
    with tarfile.open(pkg_path, "r:gz") as tf:
        names = set(tf.getnames())
    pathnames = sorted(n for n in names if n.endswith("/pathname"))
    if not pathnames:
        sys.exit("Invalid .unitypackage: no pathname entries")
    for pn in pathnames:
        guid = pn.split("/", 1)[0]
        if f"{guid}/asset" not in names or f"{guid}/asset.meta" not in names:
            sys.exit(f"Incomplete entry for {guid}")
    print(f"Verified {pkg_path}: {len(pathnames)} valid Unity assets")


def main() -> None:
    ap = argparse.ArgumentParser()
    ap.add_argument("--dll", default="")
    ap.add_argument("--runtime-dir", default="sdk/unity/UnityPackage/Runtime")
    ap.add_argument("--out", default="dist/CurrentGame-Unity-SDK.unitypackage")
    ap.add_argument("--verify", action="store_true")
    args = ap.parse_args()
    if args.verify and not args.dll:
        verify_package(args.out)
        return
    build_package(args.dll, args.runtime_dir, args.out)
    if args.verify:
        verify_package(args.out)


if __name__ == "__main__":
    main()
