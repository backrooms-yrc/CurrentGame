# Godot 4.x C++ GDExtension Guide (Zero Mono)

## Installation

1. Download `CurrentGame-Godot-GDExtension-addons.zip` from GitHub Actions (`godot-gdextension.yml`).
2. Extract into your Godot 4.3+ project root so `res://addons/currentgame/currentgame.gdextension` exists.
3. No Godot Mono / .NET required.

## GDScript Usage

```gdscript
extends Node

var client := CurrentGameClient.new()

func _ready() -> void:
    client.configure("https://game.20110208.xyz", "demo_game", "<APP_SECRET>")
    client.logged_in.connect(func(s): print("UID: ", s["uid"]))
    client.room_joined.connect(func(r): print("Room: ", r["room_id"]))
    client.login_guest("my_device_id_1234")

func _process(_delta: float) -> void:
    client.poll() # Dispatches queued background-thread events safely on main thread
```

Or add `CurrentGameNode` to your scene tree — it calls `poll()` automatically every frame.

## Supported Platforms

- Windows (`x86_64` `.dll`)
- Android (`arm64-v8a` & `x86_64` `.so`)
- macOS (`arm64;x86_64` universal `.dylib`)
- Linux (`x86_64` `.so`)
